package app

// The phone's fq 听书. The reader page grows a listen session: the chapter
// the reader is on plays as streamed audio, and a tap on the 听书 mark
// opens the player over the page. The session lives outside the reader
// state so a trip out of the book keeps the voice going -- the reader's
// mini bar returns when the book does.
//
// The sound rides the same media.OpenAudio pipeline 喜马拉雅 plays through;
// a chapter that answers CENC-encrypted goes through the decrypting plan
// first (media.OpenAudioCENC), the key the fq client derived from the
// stream's own spade envelope. Chapters connect one to the next as they
// end, the desktop fq_tts state machine's 连播 with a real voice.

import (
	"context"
	"errors"
	"log"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/media"
	"douyin/internal/speech"
)

// fqListenSpeedMin/Max bound the player's linear speed slider; the mygo
// engine stretches time without shifting pitch, so any step reads fine.
const (
	fqListenSpeedMin     = 0.75
	fqListenSpeedMax     = 4.0
	fqListenSpeedDefault = 1.0
)

// normalizeListenSpeed bounds a remembered speed and maps 0 (or a bad value)
// to the default, so a settings file without one reads as 1x.
func normalizeListenSpeed(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return fqListenSpeedDefault
	}
	if v < fqListenSpeedMin {
		return fqListenSpeedMin
	}
	if v > fqListenSpeedMax {
		return fqListenSpeedMax
	}
	return v
}

// mobFQL is the one listen session; the reader's player page covers it.
var mobFQL struct {
	on       bool
	open     bool
	loading  bool
	paused   bool
	ended    bool
	errMsg   string
	sourceID string
	bookID   string
	title    string // the book's title
	cover    string
	chapters []fq.ChapterMeta
	cur      int
	audio    *media.Music
	speed    float64
	gen      int // the session's generation; a new one retires the old resolve

	// The voice's source: "smart", 番茄's own 智能朗读 -- the chapter
	// synthesized by the server and played as an audio stream, no phone voice
	// needed -- or "tts", the written chapter read aloud here by the phone's
	// engine or the configured cloud voice. The player's pill switches.
	mode         string
	voice        mobFQVoice // the reader: the phone's engine or a cloud voice
	paras        []string   // the chapter's text, one段落 a step
	paraIdx      int        // the paragraph the voice is on
	paraTotal    int        // how many the chapter has
	settingsOpen bool       // the 朗读设置 sheet covers the player

	// 智能朗读's own voice: the id the ear picked, and the book's list of
	// them with their real names, loaded once per book.
	tone     string
	tones    []fq.ListenTone
	tonesFor string // the book the list belongs to
	pickOpen bool   // the 音色 sheet covers the player

	seekV     float64 // the seek bar's seconds while a drag moves it
	seekDirty bool
	seekAt    float64 // where the drag rested, applied the frame it rests

	// The chapter text the player page follows, for 智能朗读 as well as the
	// local voice: what the page reads along with.
	text       []string  // the current chapter's paragraphs
	textItem   string    // the chapter the paragraphs belong to
	textY      []float32 // each paragraph's content-space Y, measured as drawn
	textAt     int       // the paragraph the page last followed
	textSnap   bool      // the column still has to scroll onto textAt
	textScroll ui.ScrollState
	textViewH  float32

	// The landscape console's own scroll: the left column holds every control
	// and may run past a short screen's height.
	ctlScroll ui.ScrollState
	// ctlNat is the console content's own height, measured once per layout
	// so the column can stretch to the screen and spread its groups instead
	// of resting in the top-left with the foot of the pane left empty. ctlKey
	// names what was measured; ctlClean says the last frame drew it with no
	// height given.
	ctlNat   float32
	ctlKey   string
	ctlClean bool
}

// fqListenTTS is the test seam the TTS reads through; prod uses the phone's
// system reader, and nil says this device has none.
var fqListenTTS = func() (speech.Speaker, error) { return speech.NewSpeaker() }

// mobileFQListenStart starts (or retakes) the listen session at the chapter
// the reader is on. The reader keeps its page; the voice starts under it.
func (a *app) mobileFQListenStart() {
	r := mobFQRead
	if r == nil || len(r.chapters) == 0 {
		return
	}
	if mobFQL.on && mobFQL.bookID == r.bookID && mobFQL.sourceID == r.sourceID {
		// The same book already speaks: jump to this chapter.
		mobFQL.cur = r.cur
		mobFQL.open = true
		a.mobileFQListenPlay(mobFQL.cur)
		a.redraw()
		return
	}
	a.mobileFQListenStop()
	mobFQL.on = true
	mobFQL.open = true
	mobFQL.sourceID, mobFQL.bookID = r.sourceID, r.bookID
	mobFQL.title = fqFirstNonEmpty(r.title, "番茄小说")
	mobFQL.cover = r.covr
	mobFQL.chapters = r.chapters
	mobFQL.cur = r.cur
	mobFQL.speed = normalizeListenSpeed(a.listenSpeed)
	mobFQL.mode = "smart"
	mobFQL.tone = strings.TrimSpace(a.listenTone)
	mobFQL.tones = nil
	mobFQL.tonesFor = ""
	mobFQL.ctlScroll = ui.ScrollState{}
	mobFQL.ctlNat, mobFQL.ctlKey, mobFQL.ctlClean = 0, "", false
	a.mobileFQListenPlay(mobFQL.cur)
	a.redraw()
}

// mobileFQListenStop ends the session: the voice closes, the page reverts.
func (a *app) mobileFQListenStop() {
	if mobFQL.audio != nil {
		mobFQL.audio.Close()
	}
	mobFQL.audio = nil
	if mobFQL.voice != nil {
		_ = mobFQL.voice.Stop()
	}
	mobFQL.on, mobFQL.open = false, false
	mobFQL.errMsg, mobFQL.loading = "", false
	mobFQL.settingsOpen = false
	mobFQL.text, mobFQL.textItem, mobFQL.textY = nil, "", nil
	mobFQL.textAt, mobFQL.textSnap, mobFQL.textViewH = -1, false, 0
	mobFQL.textScroll = ui.ScrollState{}
	mobFQL.ctlScroll = ui.ScrollState{}
	mobFQL.ctlNat, mobFQL.ctlKey, mobFQL.ctlClean = 0, "", false
	mobFQL.gen++
}

// mobileFQListenPlaying reports whether the voice is live and not paused.
func mobileFQListenPlaying() bool {
	if !mobFQL.on || mobFQL.paused {
		return false
	}
	// A stream is the truth while one is open: 智能朗读 is the server's own
	// reading, played as audio, so it is not the phone's voice running.
	if mobFQL.audio != nil {
		return mobFQL.audio.Playing()
	}
	return mobFQL.voice != nil
}

// mobileFQListenResolve fetches one chapter's playable stream. It runs on
// the caller's goroutine and hands the answer back through the returned
// closure, which the post applies on the main thread.
func (a *app) mobileFQListenResolve(svc *fq.Service, bookID, itemID, mode string, gen int) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		stream, tone, err := a.mobileFQListenStream(ctx, svc, bookID, itemID)
		voices := mobFQL.tones
		if !mobileFQListenVoicesLoaded(bookID) {
			voices = fqListenVoices(ctx, svc, bookID)
		}
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen {
				return
			}
			if len(voices) > 0 && mobFQL.bookID == bookID {
				mobFQL.tones, mobFQL.tonesFor = voices, bookID
			}
			if err != nil || stream == nil {
				mobFQL.loading = false
				// The server has no audio at all: only a local or cloud
				// voice can still read the text.
				if a.mobileFQVoice() != nil {
					mobFQL.mode = "tts"
					a.mobileFQListenSpeakChapter(gen)
					a.redraw()
					return
				}
				if err != nil {
					mobFQL.errMsg = fqListenAudioError(err)
				} else {
					mobFQL.errMsg = "这本书没有可播放的音频"
				}
				a.redraw()
				return
			}
			// 智能朗读: the server synthesized the chapter in that voice and
			// the stream carries it -- the official app's own reading.
			mobFQL.mode, mobFQL.tone = "smart", tone
			a.mobileFQListenOpen(stream, gen)
		})
	}()
}

// mobileFQListenStream asks for the chapter's audio in the official order:
// the default tone first when 真人音频 is asked for, then the book's 智能朗读
// voices -- a pure-TTS book answers NO_THIS_TONE for tone 0, and the reader
// voice is what actually has sound. It returns the tone that answered.
func (a *app) mobileFQListenStream(ctx context.Context, svc fqAudioSource, bookID, itemID string) (*fq.AudioStream, string, error) {
	var firstErr error
	// A few voices are worth a try; walking every id of a long list spends
	// the resolve's whole budget on a book that has no reading audio anyway.
	for i, tone := range a.mobileFQListenTones(ctx, svc, bookID) {
		if i >= 3 {
			break
		}
		stream, err := svc.ListenAudioStream(ctx, "fq", bookID, itemID, tone)
		log.Printf("fq listen: %s/%s tone %s -> err=%v stream=%v", bookID, itemID, tone, err, stream != nil)
		if err == nil && stream != nil {
			return stream, tone, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = errors.New("这本书没有可播放的音频")
	}
	return nil, "", firstErr
}

// mobileFQListenTones is the 智能朗读 voices to try: the default reading voice
// first, then whatever the book's own voice list names.
func (a *app) mobileFQListenTones(ctx context.Context, svc fqAudioSource, bookID string) []string {
	var out []string
	seen := map[string]bool{}
	// The voice the ear picked comes first: one ask, not a walk. Without a
	// pick, 甜美少女音 (1) is the app's own default reading voice -- asking
	// it first beats walking the list's head, whose older ids the server no
	// longer serves.
	if picked := strings.TrimSpace(mobFQL.tone); picked != "" {
		seen[picked] = true
		out = append(out, picked)
	} else {
		seen["1"] = true
		out = append(out, "1")
	}
	voices := mobFQL.tones
	if !mobileFQListenVoicesLoaded(bookID) {
		voices = fqListenVoices(ctx, svc, bookID)
	}
	for _, t := range voices {
		id := strings.TrimSpace(t.ID)
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		// A book whose voice list did not answer still has the app's own
		// default reading voice.
		out = []string{"1"}
	}
	return out
}

// fqListenVoices is the book's 智能朗读 voices with their names. It is a
// pure fetch: the resolve runs it on a background goroutine, so the session's
// own copy is only ever written back on the frame thread.
func fqListenVoices(ctx context.Context, svc fqAudioSource, bookID string) []fq.ListenTone {
	tones := svc.AudioTones(ctx, "fq", bookID)
	named := make([]fq.ListenTone, 0, len(tones))
	for _, t := range tones {
		if id := strings.TrimSpace(t.ID); id != "" && id != "0" {
			named = append(named, t)
		}
	}
	return named
}

// mobileFQListenVoicesLoaded reports whether the session already holds the
// current book's voice list.
func mobileFQListenVoicesLoaded(bookID string) bool {
	return len(mobFQL.tones) > 0 && mobFQL.tonesFor == bookID
}

// mobileFQListenLoadVoices fills the session's voice list in the background,
// once per book, for the 音色 picker.
func (a *app) mobileFQListenLoadVoices() {
	if !mobFQL.on || mobileFQListenVoicesLoaded(mobFQL.bookID) {
		return
	}
	bookID := mobFQL.bookID
	f := a.ensureFQ()
	if f == nil || f.svc == nil {
		return
	}
	svc := f.svc
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		voices := fqListenVoices(ctx, svc, bookID)
		a.post(func() {
			if !mobFQL.on || mobFQL.bookID != bookID || len(voices) == 0 {
				return
			}
			mobFQL.tones, mobFQL.tonesFor = voices, bookID
			a.redraw()
		})
	}()
}

// mobileFQListenToneLabel names the 智能朗读 voice in play.
func (a *app) mobileFQListenToneLabel() string {
	for _, t := range mobFQL.tones {
		if t.ID == mobFQL.tone {
			return t.Label
		}
	}
	if mobFQL.tone != "" {
		return "音色 " + mobFQL.tone
	}
	return "默认音色"
}

// fqListenAudioError turns the endpoint's codes into something the player
// page can show: a book without narration has no audio, not a crash.
func fqListenAudioError(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "NO_THIS_TONE"), strings.Contains(msg, "no available"):
		return "这本书还没有智能朗读音频"
	case strings.Contains(msg, "未获取到音频地址"):
		return "这本书没有可播放的音频"
	}
	return msg
}

// fqAudioSource is the slice of the fq service the player asks for sound: the
// chapter's stream by tone, and the voices a book offers.
type fqAudioSource interface {
	ListenAudioStream(ctx context.Context, sourceID, bookID, itemID, toneID string) (*fq.AudioStream, error)
	AudioTones(ctx context.Context, sourceID, bookID string) []fq.ListenTone
}

// mobileFQListenPlay loads and starts the session's chapter at index i.
func (a *app) mobileFQListenPlay(i int) {
	if i < 0 || i >= len(mobFQL.chapters) {
		return
	}
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		mobFQL.errMsg = notReady
		a.redraw()
		return
	}
	mobFQL.gen++
	gen := mobFQL.gen
	mobFQL.cur = i
	mobFQL.ended = false
	mobFQL.loading = true
	mobFQL.errMsg = ""
	if mobFQL.audio != nil {
		mobFQL.audio.Close()
		mobFQL.audio = nil
	}
	item := mobFQL.chapters[i]
	if mobFQL.mode == "tts" {
		// The local voice loads the chapter's text for its own steps; the
		// page only drops the old chapter's paragraphs now.
		if mobFQL.textItem != item.ItemID {
			mobFQL.textItem, mobFQL.text, mobFQL.textY, mobFQL.textAt = item.ItemID, nil, nil, -1
			mobFQL.textSnap = true
			mobFQL.textScroll = ui.ScrollState{}
			mobFQL.textViewH = 0
		}
	} else {
		a.mobileFQListenLoadText(item.ItemID, gen)
	}
	a.redraw()
	a.mobileFQListenResolve(svc, mobFQL.bookID, item.ItemID, mobFQL.mode, gen)
}

// mobileFQListenSpeakChapter reads the chapter at the session's cursor with
// the system's voice: its text loads (the reader's own cache serves first),
// the paragraphs speak one by one, and the last one's done walks to the next
// chapter, the 连播 of the audio mode.
func (a *app) mobileFQListenSpeakChapter(gen int) {
	if !mobFQL.on || mobFQL.gen != gen {
		return
	}
	sp := a.mobileFQVoice()
	if sp == nil {
		mobFQL.loading = false
		mobFQL.errMsg = "这台设备没有语音引擎"
		a.redraw()
		return
	}
	if mobFQL.cur >= len(mobFQL.chapters) {
		return
	}
	item := mobFQL.chapters[mobFQL.cur]
	if r := mobFQRead; r != nil && r.bookID == mobFQL.bookID && r.cur == mobFQL.cur && r.content != nil && r.content.ItemID == item.ItemID {
		// The reader sits on this chapter: its text is already in hand.
		a.post(func() {
			if mobFQL.on && mobFQL.gen == gen {
				a.mobileFQListenSpeakParas(gen, r.content.Paragraphs)
			}
		})
		return
	}
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		mobFQL.loading = false
		mobFQL.errMsg = notReady
		a.redraw()
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ch, err := svc.Chapter(ctx, mobFQL.sourceID, mobFQL.bookID, item.ItemID, false)
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen {
				return
			}
			mobFQL.loading = false
			if err != nil || ch == nil {
				mobFQL.errMsg = "章节没能读到，朗读不上"
				a.redraw()
				return
			}
			a.mobileFQListenSpeakParas(gen, ch.Paragraphs)
		})
	}()
}

// mobileFQListenSpeakParas sets the chapter's text down and starts its voice.
func (a *app) mobileFQListenSpeakParas(gen int, paras []string) {
	if !mobFQL.on || mobFQL.gen != gen {
		return
	}
	sp := a.mobileFQVoice()
	if sp == nil {
		return
	}
	clean := paras[:0:0]
	for _, p := range paras {
		if s := strings.TrimSpace(p); s != "" {
			clean = append(clean, s)
		}
	}
	mobFQL.paras = clean
	mobFQL.paraTotal = len(clean)
	mobFQL.paraIdx = 0
	mobFQL.loading = false
	mobFQL.paused = false
	mobFQL.errMsg = ""
	if mobFQL.cur < len(mobFQL.chapters) {
		mobileFQListenSetText(mobFQL.chapters[mobFQL.cur].ItemID, clean)
	}
	a.mobileFQListenSpeakStep(gen)
	a.redraw()
}

// mobileFQListenSpeakStep speaks the paragraph the cursor is on; its done
// walks to the next one, the chapter's end to the next chapter.
func (a *app) mobileFQListenSpeakStep(gen int) {
	if !mobFQL.on || mobFQL.gen != gen {
		return
	}
	sp := a.mobileFQVoice()
	if sp == nil {
		return
	}
	if mobFQL.paraIdx >= len(mobFQL.paras) {
		// The chapter is over: 连播 walks on, the book's end rests.
		if mobFQL.cur+1 < len(mobFQL.chapters) {
			a.mobileFQListenPlay(mobFQL.cur + 1)
		} else {
			mobFQL.paused = true
			a.redraw()
		}
		return
	}
	text := mobFQL.paras[mobFQL.paraIdx]
	idx := mobFQL.paraIdx
	err := sp.Speak(text, mobFQL.speed, func(failed bool, message string) {
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen || mobFQL.paraIdx != idx {
				return // a newer step took the voice
			}
			if failed {
				mobFQL.errMsg = message
				mobFQL.paused = true
				a.redraw()
				return
			}
			mobFQL.paraIdx++
			a.mobileFQListenSpeakStep(gen)
		})
	})
	// A cloud voice synthesizes the next paragraph while this one plays.
	if p, ok := sp.(interface{ Prefetch(string) }); ok && idx+1 < len(mobFQL.paras) {
		p.Prefetch(mobFQL.paras[idx+1])
	}
	if err != nil {
		mobFQL.errMsg = err.Error()
		mobFQL.paused = true
	}
	a.redraw()
}

// fqListenOpener is the test seam the player opens streams through; prod
// uses the media pipeline, encrypted streams through the CENC plan.
var fqListenOpener = func(stream *fq.AudioStream) (*media.Music, error) {
	opts := media.StreamOptions{}
	if stream.Encrypted() {
		key, keyErr := stream.Key()
		if keyErr != nil {
			return nil, keyErr
		}
		return media.OpenAudioCENC(context.Background(), stream.URL, opts, key)
	}
	return media.OpenAudio(context.Background(), stream.URL, opts)
}

// mobileFQListenOpen opens the resolved stream. An encrypted one rides the
// CENC plan; a plain one plays straight. The key belongs to the stream the
// server answered with.
func (a *app) mobileFQListenOpen(stream *fq.AudioStream, gen int) {
	if !mobFQL.on || mobFQL.gen != gen {
		return
	}
	mobFQL.loading = true
	mobFQL.errMsg = ""
	// Opening a stream reads its header and builds the decoder; on a phone
	// that is seconds of network, and the frame loop draws on the UI thread
	// this used to block.
	go func() {
		m, err := fqListenOpener(stream)
		if err != nil {
			log.Printf("fq listen: open tone=%s enc=%v -> %v", stream.ToneID, stream.Encrypted(), err)
		}
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen {
				if m != nil {
					m.Close()
				}
				return
			}
			mobFQL.loading = false
			if err != nil {
				mobFQL.errMsg = err.Error()
				a.redraw()
				return
			}
			m.SetSpeed(mobFQL.speed)
			m.Play()
			mobFQL.audio = m
			mobFQL.paused = false
			log.Printf("fq listen: playing=%v dur=%v pos=%v", m.Playing(), m.Duration(), m.Position())
			a.redraw()
		})
	}()
}

// mobileFQListenToggle flips run and pause.
func (a *app) mobileFQListenToggle() {
	if !mobFQL.on {
		return
	}
	if mobFQL.mode == "tts" && mobFQL.audio == nil {
		// The system voice has no pause: it stops, the paragraph's cursor
		// stays, and a resume reads from there.
		sp := a.mobileFQVoice()
		if mobFQL.paused {
			if sp != nil {
				mobFQL.paused = false
				a.mobileFQListenSpeakStep(mobFQL.gen)
				a.redraw()
				return
			}
		} else if sp != nil {
			sp.Stop()
		}
		mobFQL.paused = !mobFQL.paused
		a.redraw()
		return
	}
	if m := mobFQL.audio; m != nil {
		if mobFQL.paused {
			m.Play()
		} else {
			m.Pause()
		}
	}
	mobFQL.paused = !mobFQL.paused
	a.redraw()
}

// mobileFQListenStep walks one chapter, stopping at the ends of the book.
func (a *app) mobileFQListenStep(delta int) {
	if !mobFQL.on {
		return
	}
	next := mobFQL.cur + delta
	if next < 0 || next >= len(mobFQL.chapters) {
		return
	}
	a.mobileFQListenPlay(next)
}

// mobileFQListenSetSpeed rides the session's speed onto the live voice: the
// audio's rate now, the reader's next paragraph.
func (a *app) mobileFQListenSetSpeed(rate float64) {
	rate = normalizeListenSpeed(rate)
	mobFQL.speed = rate
	a.listenSpeed = rate
	a.saveSettings()
	if m := mobFQL.audio; m != nil {
		m.SetSpeed(rate)
	}
	a.redraw()
}

// mobileFQListenUse sets the voice's source and plays the chapter in it.
func (a *app) mobileFQListenUse(mode string) {
	if !mobFQL.on || mode == mobFQL.mode {
		return
	}
	mobFQL.mode = mode
	a.mobileFQListenPlay(mobFQL.cur)
	a.redraw()
}

// mobileFQListenSeek lands the seek bar's rest position on the audio.
func (a *app) mobileFQListenSeek(at time.Duration) {
	if m := mobFQL.audio; m != nil {
		m.Seek(at)
	}
}

// mobileFQListenTick is the session's clock: errors surface, a chapter's
// end moves to the next one. The reader's view calls it every frame and
// schedules the next one while the voice runs, the xm view's own loop.
func (a *app) mobileFQListenTick() {
	if !mobFQL.on {
		return
	}
	m := mobFQL.audio
	if m == nil {
		return
	}
	if err := m.Err(); err != nil && mobFQL.errMsg == "" {
		mobFQL.errMsg = err.Error()
	}
	if mobFQL.paused {
		return
	}
	if m.Ended() && !mobFQL.ended {
		mobFQL.ended = true
		if mobFQL.cur+1 < len(mobFQL.chapters) {
			a.mobileFQListenPlay(mobFQL.cur + 1)
		} else {
			// The book is over: the voice rests, the session stays for the
			// reader to dismiss.
			mobFQL.paused = true
			a.redraw()
		}
	}
}

// mobileFQListenPos/Dur are the audio's live spot and length, with the last
// answers standing in while a load replaces the stream.
func mobileFQListenPos() time.Duration {
	if m := mobFQL.audio; m != nil {
		if pos := m.Position(); pos > 0 {
			return pos
		}
	}
	return 0
}

func mobileFQListenDur() time.Duration {
	if m := mobFQL.audio; m != nil {
		if dur := m.Duration(); dur > 0 {
			return dur
		}
	}
	return 0
}

// mobileFQListenMiniBar is the strip the reader grows above its own bottom
// bar while a session lives: the chapter on the voice, and the run mark.
func (a *app) mobileFQListenMiniBar(c *ui.Context, ink, dim ui.Color) {
	if !mobFQL.on || mobFQL.open {
		return
	}
	line := ui.RGBA(0, 0, 0, 0.06)
	paper := ui.RGBA(0xEF, 0xEC, 0xE6, 1)
	ui.Row(c.Key("mob-fq-listen-bar")).Width(mobContentW()).Height(mobS(40)).Padding(0, mobS(12)).
		Gap(mobS(10)).AlignItems(ui.Center).Background(paper).Children(func() {
		chTitle := "听书中"
		if mobFQL.cur < len(mobFQL.chapters) {
			chTitle = mobFQL.chapters[mobFQL.cur].Title
		}
		if mobFQL.loading {
			chTitle = "加载中…"
		} else if msg := strings.TrimSpace(mobFQL.errMsg); msg != "" {
			chTitle = msg
		}
		ui.Row(c.Key("mob-fq-listen-open")).Grow(1).MinWidth(0).Height(mobS(34)).Gap(mobS(6)).
			AlignItems(ui.Center).OnClick(func() {
			mobFQL.open = true
			a.redraw()
		}).Children(func() {
			ui.Icon(c, xmIconHeadphones).Size(mobS(13), mobS(13)).TextColor(dim)
			ui.Text(c, chTitle).FontSize(mobS(12)).TextColor(ink).MaxLines(1).SingleLine()
		})
		ui.Box(c.Key("mob-fq-listen-pp")).Size(mobS(30), mobS(30)).Radius(mobS(mobRadChip)).
			AlignItems(ui.Center).Justify(ui.Center).Background(line).OnClick(func() {
			a.mobileFQListenToggle()
		}).Children(func() {
			ui.Icon(c, onOff(mobFQL.paused, iconPlay, iconPause)).Size(mobS(12), mobS(12)).TextColor(ink)
		})
	})
}

// mobileFQListenCover draws the book's cover from the fq cache, the title's
// first character standing in until the fetch lands.
func (a *app) mobileFQListenCover(c *ui.Context, side float32, dim ui.Color) {
	f := a.ensureFQ()
	if f != nil && f.img != nil && strings.TrimSpace(mobFQL.cover) != "" {
		if bmp := f.img.getSized(mobFQL.cover, int(side*2)); bmp != nil {
			ui.Image(c, bmp).Fill().Fit(ui.Cover)
			return
		}
	}
	ui.Column(c).Fill().Center().Gap(mobS(4)).Padding(mobS(8)).Children(func() {
		ui.Icon(c, xmIconHeadphones).Size(mobS(22), mobS(22)).TextColor(dim)
		if t := strings.TrimSpace(mobFQL.title); t != "" {
			ui.Text(c, t).FontSize(mobS(10.5)).TextColor(dim).TextAlign(ui.Center).MaxLines(2)
		}
	})
}

// mobileFQListenView is the player page the reader's body shows while the
// session's player is open. A handset held upright gets the cover and the
// chapter at the top, the chapter's text following the voice through the
// middle, and the console at the foot; held sideways the console takes a
// narrow column on the left and the text follows on the right.
func (a *app) mobileFQListenView(c *ui.Context, ink, dim ui.Color) {
	if mobFQL.pickOpen {
		a.mobileFQListenToneSheet(c, ink, dim)
		return
	}
	if mobFQL.settingsOpen {
		a.mobileFQVoiceSheet(c, ink, dim)
		return
	}
	paper := ui.RGBA(0xF7, 0xF5, 0xF0, 1)
	rule := ui.RGBA(0, 0, 0, 0.08)
	if mob.w > mob.h {
		// 横屏: 左侧窄控制台，右侧正文跟随朗读进度.
		leftW := max(mobS(250), min(mob.w*0.36, mobS(330)))
		rightW := mob.w - leftW - 1
		ui.Row(c.Key("mob-fq-listen")).Width(mobContentW()).Grow(1).Background(paper).Children(func() {
			// The console fills the pane's height: its groups spread from the
			// header at the top to the controls at the foot, rather than
			// bunching in the top-left over an empty lower half. When the
			// controls run taller than a short landscape screen, the measured
			// height wins and the pane scrolls as before.
			w := leftW - mobS(28)
			errTag := "e0"
			if strings.TrimSpace(mobFQL.errMsg) != "" {
				errTag = "e1"
			}
			ctlKey := mobFQL.bookID + "|" + strconv.Itoa(mobFQL.cur) + "|" + mobFQL.mode + "|" + errTag +
				"|" + strconv.Itoa(int(leftW)) + "x" + strconv.Itoa(int(mob.h))
			if mobFQL.ctlKey != ctlKey {
				mobFQL.ctlKey, mobFQL.ctlNat, mobFQL.ctlClean = ctlKey, 0, false
			}
			var inner ui.Element
			ctl := ui.Scroll(c.Key("mob-fq-listen-ctlcol")).Width(leftW).Height(mob.h).
				TrackScroll(&mobFQL.ctlScroll)
			ctl.Children(func() {
				inner = ui.Column(c.Key("mob-fq-listen-ctlcol-in")).Width(leftW).
					Padding(mobS(10), mobS(14), mobS(12), mobS(14)).Gap(mobS(8))
				if mobFQL.ctlNat > 0 {
					inner.Height(max(mobFQL.ctlNat, mob.h)).Justify(ui.SpaceBetween)
				}
				inner.Children(func() {
					a.mobileFQListenHeader(c, ink, dim, w)
					a.mobileFQListenInfo(c, ink, dim, w, true)
					a.mobileFQListenControls(c, ink, dim, w)
				})
			})
			if mobFQL.ctlNat <= 0 {
				if !mobFQL.ctlClean {
					// Let one frame draw the column at its own height before
					// reading it: Bounds is the frame already laid out, and
					// the frame just built was given no height to follow.
					mobFQL.ctlClean = true
					c.AnimationFrame()
				} else if h := inner.Bounds().H; h > 0 {
					mobFQL.ctlNat = h
					c.AnimationFrame()
				}
			}
			ui.Box(c.Key("mob-fq-listen-rule")).Width(1).Height(mob.h).Background(rule)
			ui.Box(c.Key("mob-fq-listen-textslot")).Width(rightW).Height(mob.h).Children(func() {
				a.mobileFQListenText(c, ink, dim, rightW)
			})
		})
		return
	}
	// 竖屏: 顶部封面与章节，中间正文跟随，下部控制台.
	ui.Column(c.Key("mob-fq-listen")).Width(mobContentW()).Grow(1).Background(paper).Children(func() {
		w := mobContentW() - mobS(32)
		ui.Column(c.Key("mob-fq-listen-head")).Width(mobContentW()).
			Padding(mobS(8), mobS(16), 0, mobS(16)).Gap(mobS(8)).Children(func() {
			a.mobileFQListenHeader(c, ink, dim, w)
			a.mobileFQListenInfo(c, ink, dim, w, false)
		})
		ui.Box(c.Key("mob-fq-listen-textslot")).Width(mobContentW()).Grow(1).Children(func() {
			a.mobileFQListenText(c, ink, dim, mobContentW())
		})
		ui.Column(c.Key("mob-fq-listen-ctl")).Width(mobContentW()).
			Padding(mobS(4), mobS(16), mobS(12), mobS(16)).Gap(mobS(8)).Children(func() {
			a.mobileFQListenControls(c, ink, dim, w)
		})
	})
}

// mobileFQListenHeader is the page's top line: back to the reader, the word
// standing for the session, and the stop mark.
func (a *app) mobileFQListenHeader(c *ui.Context, ink, dim ui.Color, w float32) {
	ui.Row(c.Key("mob-fq-listen-bar")).Width(w).Height(mobS(36)).AlignItems(ui.Center).Children(func() {
		ui.Box(c.Key("mob-fq-listen-back")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
			AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
			mobFQL.open = false
			a.redraw()
		}).Children(func() {
			ui.Icon(c, iconChevronDown).Size(mobS(18), mobS(18)).TextColor(ink)
		})
		ui.Text(c, "正在听书").FontSize(mobS(13)).TextColor(dim).Grow(1).TextAlign(ui.Center).SingleLine()
		ui.Box(c.Key("mob-fq-listen-stop")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).
			AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
			a.mobileFQListenStop()
			a.redraw()
		}).Children(func() {
			ui.Text(c, "停止").FontSize(mobS(12)).TextColor(dim)
		})
	})
}

// mobileFQListenInfo is the cover and the chapter on the voice.
func (a *app) mobileFQListenInfo(c *ui.Context, ink, dim ui.Color, w float32, land bool) {
	chTitle := "暂无章节"
	if mobFQL.cur < len(mobFQL.chapters) {
		chTitle = mobFQL.chapters[mobFQL.cur].Title
	}
	side := mobS(54)
	if !land {
		side = mobS(70)
	} else {
		// Sideways the pane has height to spend: a larger jacket gives the
		// book's block some weight between the header and the controls.
		side = mobS(84)
	}
	line := ui.RGBA(0, 0, 0, 0.08)
	ui.Row(c.Key("mob-fq-listen-info")).Width(w).Gap(mobS(12)).AlignItems(ui.Center).Children(func() {
		ui.Box(c.Key("mob-fq-listen-cv")).Size(side, side).Radius(mobS(14)).Clip().
			AlignItems(ui.Center).Justify(ui.Center).Background(line).Children(func() {
			a.mobileFQListenCover(c, side, dim)
		})
		ui.Column(c.Key("mob-fq-listen-tx")).Grow(1).MinWidth(0).Gap(mobS(3)).Children(func() {
			ui.Text(c, chTitle).FontSize(mobS(15)).FontWeight(700).TextColor(ink).MaxLines(2)
			ui.Text(c, mobFQL.title).FontSize(mobS(12)).TextColor(dim).MaxLines(1).SingleLine()
			if msg := strings.TrimSpace(mobFQL.errMsg); msg != "" {
				ui.Text(c, msg).FontSize(mobS(11)).TextColor(ui.Hex("#c0564f")).MaxLines(2)
			}
		})
	})
}

// mobileFQListenControls is the console: voice source, the voice and its
// sheets, the seek bar, the transport and the speed line.
func (a *app) mobileFQListenControls(c *ui.Context, ink, dim ui.Color, w float32) {
	line := ui.RGBA(0, 0, 0, 0.08)
	// One group, so the landscape column can space header, book and console
	// apart as three blocks instead of loosening every row.
	ui.Column(c.Key("mob-fq-listen-ctlgroup")).Width(w).Gap(mobS(8)).Children(func() {
		// The voice's source: 智能朗读 (server-synthesized audio) or TTS 朗读 (the
		// phone's engine or the configured cloud voice).
		ui.Row(c.Key("mob-fq-listen-src")).Width(w).Gap(mobS(8)).Children(func() {
			for _, m := range []struct{ id, label string }{{"smart", "智能朗读"}, {"tts", "TTS 朗读"}} {
				src := m
				on := mobFQL.mode == src.id
				ui.Box(c.Key("mob-fq-listen-src-" + src.id)).Grow(1).Height(mobS(30)).Radius(mobS(mobRadChip)).
					AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
					a.mobileFQListenUse(src.id)
				}).Background(onOff(on, ui.Hex("#C8554A").Alpha(0.15), line)).Children(func() {
					ui.Text(c, src.label).FontSize(mobS(12.5)).FontWeight(onOff(on, 700, 500)).
						TextColor(onOff(on, ui.Hex("#C8554A"), ink)).SingleLine()
				})
			}
		})
		// What reads the text, and the way to change it.
		ui.Row(c.Key("mob-fq-listen-voice")).Width(w).Height(mobS(24)).
			AlignItems(ui.Center).Gap(mobS(8)).Children(func() {
			ui.Text(c, a.mobileFQVoiceLabel()).FontSize(mobS(11.5)).TextColor(dim).
				Grow(1).MaxLines(1).SingleLine()
			if mobFQL.mode == "smart" {
				ui.Row(c.Key("mob-fq-listen-tone-open")).Height(mobS(24)).Padding(0, mobS(10)).
					Radius(mobS(12)).AlignItems(ui.Center).Justify(ui.Center).Background(line).
					OnClick(func() {
						mobFQL.pickOpen = true
						a.mobileFQListenLoadVoices()
						a.redraw()
					}).Children(func() {
					ui.Text(c, "音色").FontSize(mobS(11.5)).TextColor(ink).SingleLine()
				})
			}
			ui.Row(c.Key("mob-fq-listen-voice-open")).Height(mobS(24)).Padding(0, mobS(10)).
				Radius(mobS(12)).AlignItems(ui.Center).Justify(ui.Center).Background(line).
				OnClick(func() {
					mobFQL.settingsOpen = true
					a.redraw()
				}).Children(func() {
				ui.Text(c, "朗读设置").FontSize(mobS(11.5)).TextColor(ink).SingleLine()
			})
		})
		a.mobileFQListenSeekRow(c, ink, dim, w)
		a.mobileFQListenTransport(c, ink, dim, w)
		// The speed line: a linear slider, not fixed steps.
		ui.Column(c.Key("mob-fq-listen-speed")).Width(w).Gap(mobS(4)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "倍速").FontSize(mobS(13)).TextColor(dim).Grow(1)
				ui.Text(c, xmFormatSpeed(mobFQL.speed)).FontSize(mobS(13)).FontWeight(700).
					TextColor(ui.Hex("#C8554A")).SingleLine()
			})
			v := mobFQL.speed
			if ui.Slider(c.Key("mob-fq-listen-speed-bar"), &v, fqListenSpeedMin, fqListenSpeedMax).
				Step(0.05).FillWidth().Label("听书倍速").Changed() {
				a.mobileFQListenSetSpeed(math.Round(v*20) / 20)
			}
		})
	})
}

// mobileFQListenTransport is the prev / play / next row.
func (a *app) mobileFQListenTransport(c *ui.Context, ink, dim ui.Color, w float32) {
	ui.Row(c.Key("mob-fq-listen-ctl")).Width(w).Height(mobS(60)).
		AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(36)).Children(func() {
		prevOn := mobFQL.cur > 0
		nextOn := mobFQL.cur < len(mobFQL.chapters)-1
		ui.Box(c.Key("mob-fq-listen-prev")).Size(mobS(44), mobS(44)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
			Justify(ui.Center).OnClick(func() {
			a.mobileFQListenStep(-1)
		}).Children(func() {
			ui.Icon(c, xmIconPrevTrack).Size(mobS(20), mobS(20)).
				TextColor(onOff(prevOn, ink, dim))
		})
		ui.Box(c.Key("mob-fq-listen-pp")).Size(mobS(60), mobS(60)).Radius(mobS(mobRadGroup)).AlignItems(ui.Center).
			Justify(ui.Center).OnClick(func() {
			a.mobileFQListenToggle()
		}).Background(ui.Hex("#C8554A")).Children(func() {
			if mobFQL.loading {
				ui.Spinner(c).TextColor(white)
				return
			}
			ui.Icon(c, onOff(mobFQL.paused, iconPlay, iconPause)).Size(mobS(25), mobS(25)).TextColor(white)
		})
		ui.Box(c.Key("mob-fq-listen-next")).Size(mobS(44), mobS(44)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
			Justify(ui.Center).OnClick(func() {
			a.mobileFQListenStep(1)
		}).Children(func() {
			ui.Icon(c, xmIconNextTrack).Size(mobS(20), mobS(20)).
				TextColor(onOff(nextOn, ink, dim))
		})
	})
}

// mobileFQListenSetText installs the chapter's paragraphs on the following
// view and resets its scroll mark: a new chapter starts from its top.
func mobileFQListenSetText(itemID string, paras []string) {
	if mobFQL.textItem == itemID && len(paras) > 0 && len(mobFQL.text) == len(paras) {
		return
	}
	mobFQL.textItem = itemID
	mobFQL.text = paras
	mobFQL.textY = nil
	mobFQL.textAt = -1
	mobFQL.textSnap = true
	mobFQL.textScroll = ui.ScrollState{}
	mobFQL.textViewH = 0
}

// mobileFQListenLoadText fetches the chapter's paragraphs for the following
// view (智能朗读 plays an audio stream, so its text is not loaded by the voice).
func (a *app) mobileFQListenLoadText(itemID string, gen int) {
	if mobFQL.textItem == itemID && len(mobFQL.text) > 0 {
		return
	}
	if mobFQL.textItem != itemID {
		mobFQL.textItem = itemID
		mobFQL.text, mobFQL.textY, mobFQL.textAt = nil, nil, -1
		mobFQL.textSnap = true
		mobFQL.textScroll = ui.ScrollState{}
		mobFQL.textViewH = 0
	}
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		_ = notReady
		return
	}
	sourceID, bookID := mobFQL.sourceID, mobFQL.bookID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ch, err := svc.Chapter(ctx, sourceID, bookID, itemID, false)
		if err != nil || ch == nil {
			return
		}
		clean := make([]string, 0, len(ch.Paragraphs))
		for _, p := range ch.Paragraphs {
			if s := strings.TrimSpace(p); s != "" {
				clean = append(clean, s)
			}
		}
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen || mobFQL.textItem != itemID {
				return
			}
			mobileFQListenSetText(itemID, clean)
			a.redraw()
		})
	}()
}

// fqListenTextCursor finds the paragraph the voice is on: the exact step for
// the local voice, and for 智能朗读 the paragraph whose share of the chapter's
// characters lands on the audio clock's share of its duration.
func fqListenTextCursor() int {
	n := len(mobFQL.text)
	if n == 0 {
		return 0
	}
	if mobFQL.audio == nil && mobFQL.mode == "tts" {
		if mobFQL.paraIdx <= 0 {
			return 0
		}
		if mobFQL.paraIdx >= n {
			return n - 1
		}
		return mobFQL.paraIdx
	}
	dur := mobileFQListenDur().Seconds()
	pos := mobileFQListenPos().Seconds()
	if dur <= 0 || pos <= 0 {
		return 0
	}
	return fqListenTextAt(pos/dur, mobFQL.text)
}

// fqListenTextAt picks the paragraph at frac (0..1) of the chapter's spoken
// characters: each paragraph weighs as its rune count, not one row each.
func fqListenTextAt(frac float64, text []string) int {
	n := len(text)
	if n == 0 || frac <= 0 {
		return 0
	}
	if frac >= 1 {
		return n - 1
	}
	total := 0
	for _, p := range text {
		total += utf8.RuneCountInString(p)
	}
	if total <= 0 {
		return 0
	}
	target := int(frac * float64(total))
	acc := 0
	for i, p := range text {
		acc += utf8.RuneCountInString(p)
		if target < acc {
			return i
		}
	}
	return n - 1
}

// mobileFQListenText is the book text following the voice: the paragraph
// being read is colored, the ones already heard fade, and the column scrolls
// to keep the current one in view.
func (a *app) mobileFQListenText(c *ui.Context, ink, dim ui.Color, w float32) {
	if len(mobFQL.text) == 0 {
		ui.Column(c.Key("mob-fq-listen-text-empty")).Width(w).Grow(1).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			msg := "正在载入本章文字…"
			if !mobFQL.loading && mobFQL.errMsg == "" {
				msg = "这一章没有可显示的文字"
			}
			ui.Text(c, msg).FontSize(mobS(12.5)).TextColor(dim).TextAlign(ui.Center)
		})
		return
	}
	at := fqListenTextCursor()
	if len(mobFQL.textY) != len(mobFQL.text) {
		mobFQL.textY = make([]float32, len(mobFQL.text))
		for i := range mobFQL.textY {
			mobFQL.textY[i] = -1
		}
	}
	needFollow := mobFQL.textSnap || mobFQL.textAt != at
	if needFollow && mobFQL.textY[at] >= 0 && mobFQL.textViewH > 0 {
		target := float32(0)
		if at > 0 {
			target = mobFQL.textY[at] - mobFQL.textViewH*0.30
		}
		if maxY := mobFQL.textScroll.MaxY; maxY > 0 {
			target = min(max(target, 0), maxY)
		} else {
			target = max(target, 0)
		}
		mobFQL.textScroll.Y = target
		mobFQL.textAt = at
		mobFQL.textSnap = false
		needFollow = false
	}
	yScroll := mobFQL.textScroll.Y
	accent := ui.Hex("#C8554A")
	fontSize := mobS(float32(a.fqFontSizeValue()))
	lineH := a.fqLineHeightFloat()
	sc := ui.Scroll(c.Key("mob-fq-listen-text-scroll")).Width(w).Grow(1).TrackScroll(&mobFQL.textScroll).
		Padding(mobS(14), mobS(18), mobS(22), mobS(18)).Gap(mobS(10))
	var scrollTop float32
	hasTop := false
	if sb := sc.Bounds(); sb.H > 0 {
		scrollTop, hasTop = sb.Y, true
		mobFQL.textViewH = sb.H
	}
	sc.Children(func() {
		for i, p := range mobFQL.text {
			col := ink
			if i < at {
				col = dim
			} else if i == at {
				col = accent
			}
			tx := ui.Text(c.Key("mob-fq-listen-t-"+strconv.Itoa(i)), p).FontSize(fontSize).
				LineHeight(lineH).TextColor(col)
			if hasTop {
				if pb := tx.Bounds(); pb.H > 0 {
					mobFQL.textY[i] = pb.Y - scrollTop + yScroll
				}
			}
		}
	})
	if needFollow {
		c.AnimationFrame()
	}
}

// mobileFQListenSeekRow is the progress line: the audio's drag-then-land
// bar with the session's clock, or the reader's paragraph walk.
func (a *app) mobileFQListenSeekRow(c *ui.Context, ink, dim ui.Color, w float32) {
	if mobFQL.mode == "tts" && mobFQL.audio == nil {
		ui.Column(c.Key("mob-fq-listen-tts-row")).Width(w).Gap(mobS(2)).Children(func() {
			ui.Row(c.Key("mob-fq-listen-tts-line")).Width(w).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "智能朗读").FontSize(mobS(11)).TextColor(dim).SingleLine()
				ui.Spacer(c)
				at := 0
				if mobFQL.paraTotal > 0 {
					at = min(mobFQL.paraIdx+1, mobFQL.paraTotal)
				}
				ui.Text(c, strconv.Itoa(at)+" / "+strconv.Itoa(mobFQL.paraTotal)+" 段").FontSize(mobS(11)).TextColor(ink).SingleLine()
			})
			if mobFQL.loading {
				ui.Spinner(c).TextColor(dim)
			}
		})
		return
	}
	pos := mobileFQListenPos().Seconds()
	dur := mobileFQListenDur().Seconds()
	if !mobFQL.seekDirty {
		mobFQL.seekV = pos
	}
	hi := max(dur, 1)
	ui.Column(c.Key("mob-fq-listen-seek")).Width(w).Gap(mobS(2)).Children(func() {
		ui.Row(c.Key("mob-fq-listen-seek-times")).Width(w).Children(func() {
			ui.Text(c, xmDurationClock(int(pos))).FontSize(mobS(11)).TextColor(dim).SingleLine()
			ui.Spacer(c)
			ui.Text(c, xmDurationClock(int(dur))).FontSize(mobS(11)).TextColor(dim).SingleLine()
		})
		if mobFQL.loading {
			ui.Spinner(c).TextColor(dim)
			return
		}
		if ui.Slider(c.Key("mob-fq-listen-seek-bar"), &mobFQL.seekV, 0, hi).Step(1).FillWidth().
			Label("听书进度").Changed() {
			mobFQL.seekDirty = true
			mobFQL.seekAt = mobFQL.seekV
		} else if mobFQL.seekDirty {
			mobFQL.seekDirty = false
			a.mobileFQListenSeek(time.Duration(mobFQL.seekAt) * time.Second)
		}
	})
}
