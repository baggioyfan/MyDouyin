package app

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// The phone's list page for the sources that do not feed a drama shelf: a tap
// on a poster asks that source what the poster is made of -- 人人's episodes, a
// multi-part B站 video's pages -- and the answer is a page of parts, each a tap
// from playing.
//
// 红果 keeps mobileDetailPage instead, because its feeds are already dramas:
// there is nothing to look up between the shelf and the episode list.
//
// The page is source-blind on purpose: it draws labels and calls back, so a
// source gains a list page by handing over its parts, not by teaching the phone
// about itself.

type mobPickPage struct {
	mu sync.Mutex

	title, sub, cover string
	eps               []mobEpRef
	loading           bool
	err               string
}

// mobPick is the page on screen, or nil. Like mob, it is a package variable:
// app's own fields are the ones upstream edits, and this is the phone's.
var mobPick *mobPickPage

// mobilePickOpen shows the page for a poster and fills it off the frame. A
// single-part answer plays straight away, which is what the native apps do for
// a film: opening a page to show one button would be a wasted tap.
func (a *app) mobilePickOpen(title, sub, cover string, load func(ctx context.Context) ([]mobEpRef, error)) {
	p := &mobPickPage{title: title, sub: sub, cover: cover, loading: true}
	mobPick = p
	a.redraw()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		eps, err := load(ctx)
		cancel()
		a.post(func() {
			if mobPick != p {
				return // the page was left while this was in flight
			}
			p.mu.Lock()
			p.loading = false
			p.eps = eps
			if err != nil {
				p.err = err.Error()
			}
			p.mu.Unlock()
			if err == nil && len(eps) == 1 {
				mobPick = nil
				if eps[0].play != nil {
					eps[0].play()
					return
				}
			}
			a.redraw()
		})
	}()
}

// mobilePickClose leaves the page.
func (a *app) mobilePickClose() {
	mobPick = nil
}

// mobilePickSnapshot copies what a build needs.
func (p *mobPickPage) snapshot() (title, sub, cover string, eps []mobEpRef, loading bool, errMsg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.title, p.sub, p.cover, p.eps, p.loading, p.err
}

// mobilePickView is the page: the poster and what the source calls the thing,
// then its parts.
func (a *app) mobilePickView(c *ui.Context, p *mobPickPage) {
	im := a.mobileImages()
	title, sub, cover, eps, loading, errMsg := p.snapshot()
	ui.Box(c.Key("mob-pick-page")).Width(mob.w).Grow(1).Children(func() {
		ui.Scroll(c.Key("mob-pick")).Grow(1).Padding(mobS(18), mobS(62)).Gap(mobS(14)).Children(func() {
			ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(mobS(96), mobS(128)).Radius(mobS(10)).Clip().Background(pal.well).Children(func() {
					if cover != "" {
						mobileCover(c, cover, im)
					}
				})
				ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
					ui.Text(c, title).FontSize(mobS(19)).FontWeight(600).
						TextColor(pal.strong).MaxLines(3)
					if sub != "" {
						ui.Text(c, sub).FontSize(mobS(12)).TextColor(pal.muted).MaxLines(2)
					}
				})
			})
			switch {
			case loading:
				ui.Text(c, "正在读取选集…").FontSize(mobS(12)).TextColor(pal.faint)
			case errMsg != "":
				ui.Text(c, errMsg).FontSize(mobS(12)).TextColor(pal.accent).MaxLines(4)
			case len(eps) > 1:
				ui.Text(c, "选集").FontSize(mobS(14)).FontWeight(600).TextColor(pal.strong)
				ui.Row(c).Wrap().Gap(mobS(8)).Children(func() {
					for i := range eps {
						idx := i
						label := eps[i].label
						if label == "" {
							label = strconv.Itoa(idx + 1)
						}
						ui.Row(c.Key("mob-pick-ep-"+strconv.Itoa(idx))).Size(mobS(56), mobS(42)).
							Radius(mobS(9)).AlignItems(ui.Center).Justify(ui.Center).
							Background(pal.raised).Border(1, pal.hairline).
							OnClick(func() {
								if eps[idx].play != nil {
									eps[idx].play()
								}
							}).Children(func() {
							ui.Text(c, label).FontSize(mobS(13)).TextColor(pal.text)
						})
					}
				})
			}
		})
		a.mobileBack(c)
	})
}
