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
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
	"douyin/internal/media"
)

// fqListenSpeedMin/Max bound the player's linear speed slider; the mygo
// engine stretches time without shifting pitch, so any step reads fine.
const (
	fqListenSpeedMin = 0.75
	fqListenSpeedMax = 4.0
)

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

	seekV     float64 // the seek bar's seconds while a drag moves it
	seekDirty bool
	seekAt    float64 // where the drag rested, applied the frame it rests
}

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
	mobFQL.speed = 1.0
	a.mobileFQListenPlay(mobFQL.cur)
	a.redraw()
}

// mobileFQListenStop ends the session: the audio closes, the page reverts.
func (a *app) mobileFQListenStop() {
	if mobFQL.audio != nil {
		mobFQL.audio.Close()
	}
	mobFQL.audio = nil
	mobFQL.on, mobFQL.open = false, false
	mobFQL.errMsg, mobFQL.loading = "", false
	mobFQL.gen++
}

// mobileFQListenPlaying reports whether the voice is live and not paused.
func mobileFQListenPlaying() bool {
	return mobFQL.on && !mobFQL.paused && mobFQL.audio != nil && mobFQL.audio.Playing()
}

// mobileFQListenResolve fetches one chapter's playable stream. It runs on
// the caller's goroutine and hands the answer back through the returned
// closure, which the post applies on the main thread.
func (a *app) mobileFQListenResolve(svc *fq.Service, bookID, itemID, tone string, gen int) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		stream, err := svc.AudioPlayInfo(ctx, "fq", bookID, itemID, tone)
		a.post(func() {
			if !mobFQL.on || mobFQL.gen != gen {
				return
			}
			if err != nil {
				mobFQL.loading = false
				mobFQL.errMsg = err.Error()
				a.redraw()
				return
			}
			a.mobileFQListenOpen(stream, gen)
		})
	}()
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
	a.redraw()
	a.mobileFQListenResolve(svc, mobFQL.bookID, mobFQL.chapters[i].ItemID, "0", gen)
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
	m, err := fqListenOpener(stream)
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
	mobFQL.errMsg = ""
	a.redraw()
}

// mobileFQListenToggle flips run and pause.
func (a *app) mobileFQListenToggle() {
	if !mobFQL.on {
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

// mobileFQListenSetSpeed rides the session's speed onto the live audio.
func (a *app) mobileFQListenSetSpeed(rate float64) {
	mobFQL.speed = rate
	if m := mobFQL.audio; m != nil {
		m.SetSpeed(rate)
	}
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
	ui.Row(c.Key("mob-fq-listen-bar")).Width(mob.w).Height(mobS(40)).Padding(0, mobS(12)).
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
		ui.Box(c.Key("mob-fq-listen-pp")).Size(mobS(30), mobS(30)).Radius(mobS(15)).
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
// session's player is open: cover, chapter line, progress, run controls and
// the speed row, the xm player's light-paper edition.
func (a *app) mobileFQListenView(c *ui.Context, ink, dim ui.Color) {
	paper := ui.RGBA(0xF7, 0xF5, 0xF0, 1)
	line := ui.RGBA(0, 0, 0, 0.08)
	chTitle := "暂无章节"
	if mobFQL.cur < len(mobFQL.chapters) {
		chTitle = mobFQL.chapters[mobFQL.cur].Title
	}
	ui.Column(c.Key("mob-fq-listen")).Width(mob.w).Grow(1).Padding(mobS(8), mobS(16), mobS(16), mobS(16)).
		Gap(mobS(12)).Background(paper).Children(func() {
		ui.Row(c.Key("mob-fq-listen-bar")).Width(mob.w - mobS(32)).Height(mobS(40)).AlignItems(ui.Center).Children(func() {
			ui.Box(c.Key("mob-fq-listen-back")).Size(mobS(34), mobS(34)).Radius(mobS(17)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				mobFQL.open = false
				a.redraw()
			}).Children(func() {
				ui.Icon(c, iconChevronDown).Size(mobS(18), mobS(18)).TextColor(ink)
			})
			ui.Text(c, "正在听书").FontSize(mobS(13)).TextColor(dim).Grow(1).TextAlign(ui.Center).SingleLine()
			ui.Box(c.Key("mob-fq-listen-stop")).Size(mobS(34), mobS(34)).Radius(mobS(17)).
				AlignItems(ui.Center).Justify(ui.Center).OnClick(func() {
				a.mobileFQListenStop()
				a.redraw()
			}).Children(func() {
				ui.Text(c, "停止").FontSize(mobS(12)).TextColor(dim)
			})
		})
		// The book's cover, square and as wide as fits -- the same give the
		// xm player makes on a squat screen.
		side := mob.w - mobS(64)
		if byHeight := (mob.h - mobS(330)) * 0.9; byHeight < side {
			side = byHeight
		}
		if side < mobS(110) {
			side = mobS(110)
		}
		ui.Box(c.Key("mob-fq-listen-cv")).Size(side, side).Radius(mobS(18)).Clip().
			AlignItems(ui.Center).Justify(ui.Center).Background(line).Children(func() {
			a.mobileFQListenCover(c, side, dim)
		})
		ui.Column(c.Key("mob-fq-listen-tx")).Gap(mobS(4)).Children(func() {
			ui.Text(c, chTitle).FontSize(mobS(16)).FontWeight(700).TextColor(ink).MaxLines(2)
			ui.Text(c, mobFQL.title).FontSize(mobS(12.5)).TextColor(dim).MaxLines(1).SingleLine()
		})
		if msg := strings.TrimSpace(mobFQL.errMsg); msg != "" {
			ui.Text(c, msg).FontSize(mobS(12)).TextColor(ui.Hex("#c0564f")).MaxLines(2)
		}
		a.mobileFQListenSeekRow(c, ink, dim)
		ui.Row(c.Key("mob-fq-listen-ctl")).Width(mob.w - mobS(32)).Height(mobS(64)).
			AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(36)).Children(func() {
			prevOn := mobFQL.cur > 0
			nextOn := mobFQL.cur < len(mobFQL.chapters)-1
			ui.Box(c.Key("mob-fq-listen-prev")).Size(mobS(44), mobS(44)).Radius(mobS(22)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.mobileFQListenStep(-1)
			}).Children(func() {
				ui.Icon(c, xmIconPrevTrack).Size(mobS(20), mobS(20)).
					TextColor(onOff(prevOn, ink, dim))
			})
			ui.Box(c.Key("mob-fq-listen-pp")).Size(mobS(64), mobS(64)).Radius(mobS(32)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.mobileFQListenToggle()
			}).Background(ui.Hex("#C8554A")).Children(func() {
				if mobFQL.loading {
					ui.Spinner(c).TextColor(white)
					return
				}
				ui.Icon(c, onOff(mobFQL.paused, iconPlay, iconPause)).Size(mobS(26), mobS(26)).TextColor(white)
			})
			ui.Box(c.Key("mob-fq-listen-next")).Size(mobS(44), mobS(44)).Radius(mobS(22)).AlignItems(ui.Center).
				Justify(ui.Center).OnClick(func() {
				a.mobileFQListenStep(1)
			}).Children(func() {
				ui.Icon(c, xmIconNextTrack).Size(mobS(20), mobS(20)).
					TextColor(onOff(nextOn, ink, dim))
			})
		})
		// The speed line: a linear slider, not fixed steps, so the rate
		// lands wherever the ear wants it between 0.75x and 4x.
		ui.Column(c.Key("mob-fq-listen-speed")).Width(mob.w - mobS(32)).Gap(mobS(4)).Children(func() {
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

// mobileFQListenSeekRow is the progress line, the xm player's drag-then-land
// bar with the session's clock.
func (a *app) mobileFQListenSeekRow(c *ui.Context, ink, dim ui.Color) {
	pos := mobileFQListenPos().Seconds()
	dur := mobileFQListenDur().Seconds()
	if !mobFQL.seekDirty {
		mobFQL.seekV = pos
	}
	hi := max(dur, 1)
	ui.Column(c.Key("mob-fq-listen-seek")).Width(mob.w - mobS(32)).Gap(mobS(2)).Children(func() {
		ui.Row(c.Key("mob-fq-listen-seek-times")).Width(mob.w - mobS(32)).Children(func() {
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
