package app

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// The phone's 剧场 page, and the Discover pages the feed swipes through: both
// read one list, so opening 剧场 does not fetch what the feed already has.
//
// It shares hg.Service with the desktop but keeps its own list state: the
// desktop's (hgApp.discPages) is bound to its columns and scroll positions,
// and reading it from a phone-sized frame would make the two fight over one
// cursor.

const mobileDramaChannel = "推荐"

var mobDrama struct {
	mu      sync.Mutex
	loading bool
	err     string
	items   []hg.Series
	cursor  string
	more    bool
	loaded  bool
}

// mobileTheaterPage draws the library as a grid of posters: two to a row, as
// the native 剧场 tab does, rather than the desktop's columns.
func (a *app) mobileTheaterPage(c *ui.Context) {
	mobDrama.mu.Lock()
	loading, errMsg, items, loaded := mobDrama.loading, mobDrama.err, mobDrama.items, mobDrama.loaded
	mobDrama.mu.Unlock()

	if !loaded && !loading && errMsg == "" {
		a.mobileDramaFetch("")
	}

	var im *images
	if h := a.ensureHG(); h.img != nil {
		im = h.img
		defer im.sweep()
	}

	switch {
	case errMsg != "":
		a.mobileDramaError(c, errMsg)
	case len(items) == 0:
		a.mobileFill(c, "正在加载短剧…")
	default:
		ui.Scroll(c.Key("mob-theater-list")).Grow(1).Padding(14, 14).Gap(12).Children(func() {
			cols := mobileTheaterCols(items)
			for _, row := range cols {
				ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
					for _, s := range row {
						a.mobileTheaterCell(c, s, im)
					}
				})
			}
			if loading {
				a.mobileFill(c, "加载中…")
			}
		})
	}
}

// mobileTheaterCols groups the series into rows of two, the last row short if
// the count is odd.
func mobileTheaterCols(items []hg.Series) [][]*hg.Series {
	const perRow = 2
	var rows [][]*hg.Series
	for i := range items {
		if i%perRow == 0 {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], &items[i])
	}
	return rows
}

// mobileTheaterCell is one poster: the cover at 3:4, its title under it, and
// the episode count where the native grid writes it.
func (a *app) mobileTheaterCell(c *ui.Context, s *hg.Series, im *images) {
	ui.Column(c.Key("mob-theater-" + s.ID)).Grow(1).Gap(6).
		OnClick(func() {
			open := *s
			mob.detail = &open
			c.Invalidate()
		}).
		Children(func() {
			ui.Box(c).Height(200).Radius(10).Clip().Background(pal.well).Children(func() {
				if im != nil && s.CoverURL != "" {
					if bmp := im.getSized(s.CoverURL, coverEdge); bmp != nil {
						ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).
							Fit(ui.Cover).Transition(coverFade)
					}
				}
				if s.EpisodeCount > 0 {
					ui.Row(c).Absolute().Right(6).Bottom(6).Padding(6, 2).Radius(6).
						Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
						ui.Text(c, strconv.Itoa(s.EpisodeCount)+" 集").
							FontSize(10.5).TextColor(mobRail)
					})
				}
			})
			ui.Text(c, s.Title).FontSize(13.5).FontWeight(500).TextColor(pal.strong).MaxLines(2)
			if s.Abstract != "" {
				ui.Text(c, s.Abstract).FontSize(11.5).TextColor(pal.faint).MaxLines(1)
			}
		})
}

func (a *app) mobileDramaError(c *ui.Context, msg string) {
	ui.Column(c.Key("mob-drama-err")).Grow(1).
		AlignItems(ui.Center).Justify(ui.Center).Gap(12).Padding(30, 0).Children(func() {
		ui.Text(c, "加载失败").FontSize(16).FontWeight(500).TextColor(pal.strong)
		ui.Text(c, msg).FontSize(12).TextColor(pal.muted).MaxLines(4).TextAlign(ui.Center)
		ui.Row(c).Padding(20, 9).Radius(10).Background(pal.accent).
			OnClick(func() {
				mobDrama.mu.Lock()
				mobDrama.err = ""
				mobDrama.mu.Unlock()
				a.mobileDramaFetch("")
				c.Invalidate()
			}).
			Children(func() {
				ui.Text(c, "重试").FontSize(13).TextColor(white)
			})
	})
}

// mobileFill is a one-line message centered in whatever space is left.
func (a *app) mobileFill(c *ui.Context, msg string) {
	ui.Column(c.Key("mob-fill")).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Text(c, msg).FontSize(13).TextColor(pal.muted)
	})
}

// mobileDramaFetch loads one page of Discover. cursor "" starts over.
func (a *app) mobileDramaFetch(cursor string) {
	mobDrama.mu.Lock()
	if mobDrama.loading {
		mobDrama.mu.Unlock()
		return
	}
	mobDrama.loading = true
	mobDrama.mu.Unlock()

	h := a.ensureHG()
	svc := h.svc
	if svc == nil {
		msg := h.err
		if msg == "" {
			msg = "红果客户端未就绪"
		}
		mobDrama.mu.Lock()
		mobDrama.loading = false
		mobDrama.err = msg
		mobDrama.mu.Unlock()
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		p, err := svc.Discover(ctx, mobileDramaChannel, cursor)

		mobDrama.mu.Lock()
		mobDrama.loading = false
		switch {
		case err != nil:
			if cursor == "" { // a later page's failure keeps what is already shown
				mobDrama.err = err.Error()
			}
		default:
			if cursor == "" {
				mobDrama.items = p.Items
			} else {
				mobDrama.items = append(mobDrama.items, p.Items...)
			}
			mobDrama.cursor = p.Cursor
			mobDrama.more = p.HasMore
			mobDrama.loaded = true
			mobDrama.err = ""
		}
		mobDrama.mu.Unlock()

		a.post(func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		})
	}()
}
