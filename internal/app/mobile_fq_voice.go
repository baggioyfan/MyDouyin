package app

// The phone's 听书 voice. A book whose chapters have no human narration is
// read aloud: by the phone's own engine (the speech module, Android's
// TextToSpeech), or -- when the 听书 settings name an OpenAI-compatible
// endpoint -- by a cloud voice. The cloud voice synthesizes one paragraph at
// a time, caches the clip on disk beside the desktop's 听书 cache, and plays
// it through the same mygo audio player the desktop 听书 bar uses; the next
// paragraph synthesizes while the current one plays, so the reading runs on
// without a gap at every paragraph's end.
//
// Both answer the same Speak/Stop the session's paragraph walk speaks
// through, so the player page does not care which one is behind it.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq/tts"
	"douyin/internal/speech"
)

// mobFQVoice is what the listen session reads a paragraph with: a paragraph
// at a time, done called once it finished (failed false) or stopped short
// (failed true, message says why).
type mobFQVoice interface {
	Speak(text string, rate float64, done func(failed bool, message string)) error
	Stop() error
}

// fqListenVoiceTimeout bounds one paragraph's synthesis.
const fqListenVoiceTimeout = 60 * time.Second

// mobFQCloudVoice reads through a cloud voice: the OpenAI-compatible
// endpoint the 听书 settings name.
type mobFQCloudVoice struct {
	app    *app
	prov   tts.Provider
	voice  string
	format string

	mu     sync.Mutex
	gen    int // the speech in progress; Stop and a new Speak retire it
	player tts.AudioPlayer
	off    func()
}

// mobileFQVoice returns the session's reader -- the cloud voice when the
// settings name an endpoint, otherwise the phone's own engine -- or nil
// where the device has neither.
func (a *app) mobileFQVoice() mobFQVoice {
	if mobFQL.voice != nil {
		return mobFQL.voice
	}
	if a.mobileFQCloudReady() {
		mobFQL.voice = &mobFQCloudVoice{
			app:    a,
			prov:   a.fqTTSBuildProvider(tts.ProviderOpenAI),
			voice:  fqFirstNonEmpty(a.fqTTS.openAIVoice, tts.DefaultOpenAIVoice),
			format: a.fqTTSFormatValue(),
		}
		return mobFQL.voice
	}
	s, err := fqListenTTS()
	if err != nil || s == nil {
		return nil
	}
	mobFQL.voice = s
	return mobFQL.voice
}

// mobileFQCloudReady says the settings name a usable cloud endpoint.
func (a *app) mobileFQCloudReady() bool {
	return a.fqTTSProviderValue() == tts.ProviderOpenAI && strings.TrimSpace(a.fqTTS.openAIBaseURL) != ""
}

// mobileFQVoiceReset drops the session's reader so the next paragraph reads
// through the settings as they are now.
func (a *app) mobileFQVoiceReset() {
	if mobFQL.voice == nil {
		return
	}
	_ = mobFQL.voice.Stop()
	mobFQL.voice = nil
}

// fqListenChapterKey is the cache's book key for the chapter being read.
func fqListenChapterKey() string {
	return tts.ChapterInput{SourceID: mobFQL.sourceID, BookID: mobFQL.bookID}.BookKey()
}

// fqListenChapterItem is the chapter's own id, the cache's key part.
func fqListenChapterItem() string {
	if mobFQL.cur < 0 || mobFQL.cur >= len(mobFQL.chapters) {
		return ""
	}
	return mobFQL.chapters[mobFQL.cur].ItemID
}

func (v *mobFQCloudVoice) Speak(text string, rate float64, done func(failed bool, message string)) error {
	clean := tts.NormalizeText(text)
	v.mu.Lock()
	v.gen++
	gen := v.gen
	v.closeLocked()
	v.mu.Unlock()
	if clean == "" {
		done(false, "")
		return nil
	}
	go v.read(gen, clean, rate, done)
	return nil
}

func (v *mobFQCloudVoice) read(gen int, text string, rate float64, done func(failed bool, message string)) {
	clip, err := v.clip(text)
	if err != nil {
		v.report(gen, done, "朗读没能开始："+err.Error())
		return
	}
	p, err := tts.DefaultPlayerFactory(clip)
	if err != nil {
		v.report(gen, done, "朗读没能开始："+err.Error())
		return
	}
	p.SetSpeed(tts.ClampSpeed(rate))
	p.SetPreservesPitch(true)
	off := p.OnEnd(func() {
		v.mu.Lock()
		if v.gen != gen {
			v.mu.Unlock()
			return
		}
		v.closeLocked()
		v.mu.Unlock()
		done(false, "")
	})
	v.mu.Lock()
	if v.gen != gen { // a newer paragraph or Stop took the voice
		v.mu.Unlock()
		off()
		p.Close()
		return
	}
	v.player, v.off = p, off
	v.mu.Unlock()
	p.Play()
}

// Prefetch synthesizes the next paragraph into the cache while this one
// plays, so the reading runs on without waiting.
func (v *mobFQCloudVoice) Prefetch(text string) {
	clean := tts.NormalizeText(text)
	if clean == "" {
		return
	}
	if data, ok := v.cached(clean); ok && len(data) > 0 {
		return
	}
	go func() { _, _ = v.clip(clean) }()
}

// clip answers the paragraph's audio, from the cache when it is there.
func (v *mobFQCloudVoice) clip(text string) (tts.AudioClip, error) {
	if data, ok := v.cached(text); ok {
		return tts.AudioClip{Data: data, Format: v.format}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), fqListenVoiceTimeout)
	defer cancel()
	clip, err := v.prov.Synthesize(ctx, text, v.voice)
	if err != nil {
		return tts.AudioClip{}, err
	}
	if cache := v.cache(); cache != nil && len(clip.Data) > 0 {
		_ = cache.Put(fqListenChapterKey(), fqListenChapterItem(), tts.ProviderOpenAI, v.voice, clip.Format, text, clip.Data)
	}
	return clip, nil
}

func (v *mobFQCloudVoice) cached(text string) ([]byte, bool) {
	cache := v.cache()
	if cache == nil {
		return nil, false
	}
	return cache.Get(fqListenChapterKey(), fqListenChapterItem(), tts.ProviderOpenAI, v.voice, v.format, text)
}

func (v *mobFQCloudVoice) cache() *tts.Cache {
	if v.app == nil {
		return nil
	}
	return v.app.fqTTSEnsureCache(v.app.ensureFQ())
}

func (v *mobFQCloudVoice) report(gen int, done func(failed bool, message string), msg string) {
	v.mu.Lock()
	if v.gen != gen {
		v.mu.Unlock()
		return
	}
	v.mu.Unlock()
	done(true, msg)
}

func (v *mobFQCloudVoice) Stop() error {
	v.mu.Lock()
	v.gen++
	v.closeLocked()
	v.mu.Unlock()
	return nil
}

// closeLocked silences and closes the player; call under mu.
func (v *mobFQCloudVoice) closeLocked() {
	if v.off != nil {
		v.off()
		v.off = nil
	}
	if v.player != nil {
		v.player.Close()
		v.player = nil
	}
}

// mobileFQSystemReady says the phone's own engine is there at all: the
// module answered. Whether it can really speak shows on the first reading
// (a phone with no voice service answers with a message, not sound).
func (a *app) mobileFQSystemReady() bool {
	if s, ok := mobFQL.voice.(speech.Speaker); ok {
		return s != nil
	}
	s, err := fqListenTTS()
	if err != nil || s == nil {
		return false
	}
	if mobFQL.voice == nil {
		mobFQL.voice = s
	}
	return true
}

// mobileFQVoiceLabel names what the session is reading with.
func (a *app) mobileFQVoiceLabel() string {
	if mobFQL.audio != nil || mobFQL.mode == "smart" {
		return "朗读：智能朗读 · " + a.mobileFQListenToneLabel()
	}
	if a.mobileFQCloudReady() {
		if v := strings.TrimSpace(a.fqTTS.openAIVoice); v != "" {
			return "朗读：云端 · " + v
		}
		return "朗读：云端"
	}
	return "朗读：本机语音"
}

// mobileFQVoiceApply drops the session's reader after a settings change and
// takes the chapter up again in the new voice.
func (a *app) mobileFQVoiceApply() {
	a.mobileFQVoiceReset()
	if mobFQL.on {
		a.mobileFQListenPlay(mobFQL.cur)
	}
	a.redraw()
}

// mobileFQVoiceTry reads one line with the current voice, the sheet's own
// proof that sound comes out.
func (a *app) mobileFQVoiceTry() {
	v := a.mobileFQVoice()
	if v == nil {
		a.toast = "这台设备没有语音引擎，也没有配置云端朗读"
		a.redraw()
		return
	}
	_ = v.Speak("你好，这是朗读试听。", 1, func(failed bool, msg string) {
		a.post(func() {
			if failed {
				a.toast = msg
			} else {
				a.toast = "朗读可以出声"
			}
			a.redraw()
		})
	})
	a.toast = "正在试听…"
	a.redraw()
}

// mobileFQVoiceSaveKey stores the cloud endpoint's key through the same
// secret store the desktop uses.
func (a *app) mobileFQVoiceSaveKey() {
	typed := strings.TrimSpace(a.fqTTS.keyDraft)
	if typed == "" {
		a.toast = "请先输入 API Key"
		a.redraw()
		return
	}
	store := a.fqTTSSecretStore()
	a.fqTTS.keyBusy = true
	a.fqRunSecretOp(store, func() error {
		return store.Set(fqTTSOpenAIKeyName, typed)
	}, func(err error) {
		a.fqTTS.keyBusy = false
		if err != nil {
			a.fqTTS.keyErr = err.Error()
			a.toast = "保存 API Key 失败：" + err.Error()
			a.redraw()
			return
		}
		a.fqTTS.keyErr = ""
		a.fqTTS.keyLoaded = true
		a.fqTTS.keyValue = typed
		a.fqTTS.hasKey = true
		a.fqTTS.keyDraft = ""
		a.fqTTSReconfigureIfReady()
		a.mobileFQVoiceReset()
		a.toast = "API Key 已保存"
		a.redraw()
	})
}

// mobileFQVoiceSheet is 朗读设置 -- which engine reads, the cloud
// endpoint's own fields, and a line to try it -- reachable from the player
// itself rather than buried in 设置.
func (a *app) mobileFQVoiceSheet(c *ui.Context, ink, dim ui.Color) {
	paper := ui.RGBA(0xF7, 0xF5, 0xF0, 1)
	line := ui.RGBA(0, 0, 0, 0.08)
	red := ui.Hex("#C8554A")
	prov := a.fqTTSProviderValue()
	w := mobContentW() - mobS(32)

	input := func(key string, box *ui.Handle, val *string, placeholder, label string, secret bool) {
		ui.Row(c.Key(key + "-wrap")).Width(w).Height(mobS(36)).PaddingX(mobS(10)).Radius(mobS(8)).
			AlignItems(ui.Center).Background(line).Children(func() {
			in := ui.TextInputBase(c.Key(key), val).Bind(box).Grow(1).MinWidth(0).
				Placeholder(placeholder).FontSize(mobS(12.5)).Label(label)
			if secret {
				in.Password()
			}
			if in.Changed() {
				a.fqTTSReconfigureIfReady()
				a.saveSettings()
				a.redraw()
			}
		})
	}

	ui.Column(c.Key("mob-fq-voice")).Width(mobContentW()).Grow(1).
		Padding(mobS(8), mobS(16), mobS(16), mobS(16)).Gap(mobS(12)).Background(paper).Children(func() {
		ui.Row(c.Key("mob-fq-voice-head")).Width(w).Height(mobS(34)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "朗读设置").FontSize(mobS(15)).FontWeight(700).TextColor(ink)
			ui.Spacer(c)
			ui.Row(c.Key("mob-fq-voice-close")).Height(mobS(28)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Background(line).OnClick(func() {
				mobFQL.settingsOpen = false
				a.redraw()
			}).Children(func() {
				ui.Text(c, "关闭").FontSize(mobS(12.5)).TextColor(dim)
			})
		})
		// 来源: the phone's engine, or an endpoint that synthesizes.
		ui.Column(c.Key("mob-fq-voice-prov")).Width(w).Gap(mobS(6)).Children(func() {
			ui.Text(c, "朗读来源").FontSize(mobS(13)).TextColor(ink)
			ui.Row(c).Gap(mobS(8)).Children(func() {
				for _, m := range []struct{ id, label string }{
					{tts.ProviderSystem, "本机语音"},
					{tts.ProviderOpenAI, "云端朗读"},
				} {
					opt := m
					on := prov == opt.id
					ui.Box(c.Key("mob-fq-voice-prov-" + opt.id)).Grow(1).Height(mobS(32)).Radius(mobS(mobRadControl)).
						AlignItems(ui.Center).Justify(ui.Center).
						Background(onOff(on, red.Alpha(0.15), line)).OnClick(func() {
						a.fqTTS.provider = opt.id
						a.fqTTSReconfigureIfReady()
						a.saveSettings()
						a.mobileFQVoiceApply()
					}).Children(func() {
						ui.Text(c, opt.label).FontSize(mobS(12.5)).FontWeight(onOff(on, 700, 500)).
							TextColor(onOff(on, red, ink)).SingleLine()
					})
				}
			})
		})
		if prov == tts.ProviderSystem {
			note := "用手机自带的语音引擎朗读，离线也能听。"
			color := dim
			if !a.mobileFQSystemReady() {
				note = "这台设备没有文字转语音服务：先装好系统的语音引擎，或改用云端朗读。"
				color = red
			}
			ui.Text(c, note).FontSize(mobS(11.5)).TextColor(color).MaxLines(3)
		} else {
			if !a.fqTTS.keyLoaded && !a.fqTTS.keyBusy {
				a.fqTTSEnsureKeyLoaded(nil)
			}
			input("mob-fq-voice-url", &a.fqTTS.urlBox, &a.fqTTS.openAIBaseURL,
				tts.DefaultOpenAIBaseURL, "接口地址（OpenAI 兼容 /v1）", false)
			input("mob-fq-voice-model", &a.fqTTS.modelBox, &a.fqTTS.openAIModel,
				tts.DefaultOpenAIModel, "模型", false)
			input("mob-fq-voice-tone", &a.fqTTS.voiceBox, &a.fqTTS.openAIVoice,
				tts.DefaultOpenAIVoice, "音色", false)
			ui.Column(c.Key("mob-fq-voice-key")).Width(w).Gap(mobS(4)).Children(func() {
				ak := "API Key"
				if a.fqTTS.hasKey {
					ak = "API Key（已保存，留空则不替换）"
				}
				input("mob-fq-voice-key-in", &a.fqTTS.keyBox, &a.fqTTS.keyDraft, "sk-…", ak, true)
				ui.Row(c).Height(mobS(30)).Gap(mobS(8)).AlignItems(ui.Center).Children(func() {
					ui.Row(c.Key("mob-fq-voice-key-save")).Height(mobS(30)).Padding(0, mobS(14)).Radius(mobS(mobRadChip)).
						Background(line).AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
						a.mobileFQVoiceSaveKey()
					}).Children(func() {
						ui.Text(c, "保存 Key").FontSize(mobS(12)).TextColor(ink)
					})
					if a.fqTTS.keyBusy {
						ui.Text(c, "保存中…").FontSize(mobS(11.5)).TextColor(dim)
					} else if a.fqTTS.keyErr != "" {
						ui.Text(c, a.fqTTS.keyErr).FontSize(mobS(11.5)).TextColor(red).MaxLines(2)
					} else if !a.fqTTS.keyLoaded {
						ui.Text(c, "读取中…").FontSize(mobS(11.5)).TextColor(dim)
					}
				})
			})
			ui.Text(c, "章节正文会发送到你配置的接口合成语音；音色名以接口文档为准。").
				FontSize(mobS(11.5)).TextColor(dim).MaxLines(2)
		}
		ui.Row(c.Key("mob-fq-voice-try")).Width(w).Height(mobS(38)).Radius(mobS(mobRadControl)).
			Background(red).AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
			a.mobileFQVoiceTry()
		}).Children(func() {
			ui.Text(c, "试听一句").FontSize(mobS(13)).FontWeight(600).TextColor(white)
		})
	})
}

// mobileFQListenUseTone switches 智能朗读 to another of the book's voices: the
// server synthesizes the chapter again in it, so the chapter replays from the
// start of the chapter's own stream.
func (a *app) mobileFQListenUseTone(id string) {
	if !mobFQL.on {
		return
	}
	mobFQL.tone = id
	mobFQL.mode = "tts"
	mobFQL.pickOpen = false
	a.listenTone = strings.TrimSpace(id)
	a.saveSettings()
	a.mobileFQListenPlay(mobFQL.cur)
}

// mobileFQListenToneSheet is 音色: every 智能朗读 voice the book offers, by
// the name the official app shows, one tap to switch. The sound comes from
// the server either way -- a phone without a speech engine can use all of
// them.
func (a *app) mobileFQListenToneSheet(c *ui.Context, ink, dim ui.Color) {
	paper := ui.RGBA(0xF7, 0xF5, 0xF0, 1)
	line := ui.RGBA(0, 0, 0, 0.08)
	red := ui.Hex("#C8554A")
	w := mobContentW() - mobS(32)

	ui.Column(c.Key("mob-fq-tone")).Width(mobContentW()).Grow(1).
		Padding(mobS(8), mobS(16), mobS(16), mobS(16)).Gap(mobS(10)).Background(paper).Children(func() {
		ui.Row(c.Key("mob-fq-tone-head")).Width(w).Height(mobS(34)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "音色").FontSize(mobS(15)).FontWeight(700).TextColor(ink)
			ui.Spacer(c)
			ui.Row(c.Key("mob-fq-tone-close")).Height(mobS(28)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Justify(ui.Center).Background(line).OnClick(func() {
				mobFQL.pickOpen = false
				a.redraw()
			}).Children(func() {
				ui.Text(c, "关闭").FontSize(mobS(12.5)).TextColor(dim)
			})
		})
		ui.Text(c, "番茄服务端合成的朗读音色，换一个就换一种读法。").
			FontSize(mobS(11.5)).TextColor(dim).MaxLines(2)

		if len(mobFQL.tones) == 0 {
			ui.Text(c, "正在取音色…").FontSize(mobS(12)).TextColor(dim)
			a.mobileFQListenLoadVoices()
			return
		}
		list := ui.Scroll(c.Key("mob-fq-tone-list")).Grow(1).Gap(mobS(6))
		list.Children(func() {
			for _, t := range mobFQL.tones {
				tone := t
				on := mobFQL.tone == tone.ID
				ui.Row(c.Key("mob-fq-tone-"+tone.ID)).Width(w).Height(mobS(48)).Padding(0, mobS(12)).
					Radius(mobS(10)).AlignItems(ui.Center).Gap(mobS(10)).
					Background(onOff(on, red.Alpha(0.12), line)).OnClick(func() {
					a.mobileFQListenUseTone(tone.ID)
				}).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(mobS(2)).Children(func() {
						ui.Text(c, tone.Label).FontSize(mobS(13)).FontWeight(onOff(on, 700, 500)).
							TextColor(onOff(on, red, ink)).SingleLine()
						if note := strings.TrimSpace(tone.Note); note != "" {
							ui.Text(c, note).FontSize(mobS(11)).TextColor(dim).SingleLine()
						}
					})
					if on {
						ui.Icon(c, iconCheck).Size(mobS(14), mobS(14)).TextColor(red)
					}
				})
			}
		})
	})
}
