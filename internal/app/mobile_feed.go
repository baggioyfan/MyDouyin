package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

// The phone's 推荐 page: one series to a screen, swiped up, as the native
// short-video apps do, with the action rail down the right and the title over
// the bottom of the frame.
//
// The frame is the point of this file. mobileFeedStage is the one slot the
// video goes in next -- until it does, the cover fills it and a play mark
// stands where the first frame will. Everything around the slot is already
// laid out as the phone shows it, so wiring playback moves nothing.

// mobileFeedPage is the pager. Each page is exactly the frame above the
// bottom bar, and the container snaps to one per swipe.
func (a *app) mobileFeedPage(c *ui.Context) {
	mobDrama.mu.Lock()
	loading, errMsg, items, loaded, more, cursor :=
		mobDrama.loading, mobDrama.err, mobDrama.items, mobDrama.loaded, mobDrama.more, mobDrama.cursor
	mobDrama.mu.Unlock()

	if !loaded && !loading && errMsg == "" {
		a.mobileDramaFetch("")
	}

	switch {
	case errMsg != "":
		a.mobileDramaError(c, errMsg)
		return
	case len(items) == 0:
		a.mobileFill(c, "正在加载推荐…")
		return
	}

	var im *images
	if h := a.ensureHG(); h.img != nil {
		im = h.img
		defer im.sweep()
	}

	w, h := mob.w, mob.h-mobileChromeH()
	if h < mobMinBodyH {
		h = mobMinBodyH
	}

	// The feed goes on for as long as the cursor does: fetching a few pages
	// before the end keeps the swipe from stopping on the last one.
	if more && !loading && cursor != "" && int(mob.feed.Y/h) >= len(items)-3 {
		a.mobileDramaFetch(cursor)
	}

	ui.Scroll(c.Key("mob-feed")).Width(w).Height(h).Grow(1).
		ScrollSnap(ui.SnapMandatory).TrackScroll(&mob.feed).
		Children(func() {
			for i := range items {
				a.mobileFeedItem(c, &items[i], w, h, im)
			}
		})
}

// mobileFeedItem is one screen: the stage, the scrims that make the text over
// it readable, and the overlays the native feed puts there. The overlays come
// after the stage so they take the taps, and after one another in the order
// they stack.
func (a *app) mobileFeedItem(c *ui.Context, s *hg.Series, w, h float32, im *images) {
	ui.Box(c.Key("mob-feed-" + s.ID)).Width(w).Height(h).Shrink(0).
		SnapAlign(ui.Start).Clip().Background(mobInk).
		OnClick(func() {
			open := *s
			mob.detail = &open
			c.Invalidate()
		}).Children(func() {
		mobileFeedStage(c, s, im)
		// Under the text: dark at the foot, and a little at the head so the
		// system's bars stay legible over a bright frame.
		ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(h*0.52).
			Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.82), 180)
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Height(140).
			Gradient(ui.RGBA(0, 0, 0, 0.42), ui.RGBA(0, 0, 0, 0), 180)
		mobileFeedPlayMark(c)
		mobileFeedRail(c)
		a.mobileFeedMeta(c, s)
	})
}

// mobileFeedStage is where the video plays. It holds the cover until the
// player is wired here: a full-bleed, slightly held-back still, so the frame
// reads as the video it will become and not as a list cell.
func mobileFeedStage(c *ui.Context, s *hg.Series, im *images) {
	ui.Box(c.Key("mob-stage-" + s.ID)).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		Background(ui.Hex("#141416")).Children(func() {
		if im == nil || s.CoverURL == "" {
			return
		}
		bmp := im.getSized(s.CoverURL, coverEdge)
		if bmp == nil {
			return
		}
		ui.Image(c, bmp).Absolute().Top(0).Left(0).Right(0).Bottom(0).
			Fit(ui.Cover).Transition(coverFade).Opacity(0.9)
	})
}

// mobileFeedPlayMark sits in the middle where the native player's own big
// mark shows before it starts, and is what a tap on the frame answers with
// until the video plays there.
func mobileFeedPlayMark(c *ui.Context) {
	ui.Column(c.Key("mob-feed-play")).Absolute().Top(0).Left(0).Right(0).Bottom(0).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Row(c).Size(62, 62).Radius(31).Background(ui.RGBA(0, 0, 0, 0.36)).
			AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(c, iconPlay).Size(26, 26).TextColor(mobRail)
		})
	})
}

// mobileFeedRail is the column the native feed puts down the right: like,
// comment, collect, share. The counts wait on the same client calls the
// desktop makes; the rail already has their room.
func mobileFeedRail(c *ui.Context) {
	ui.Column(c.Key("mob-feed-rail")).Absolute().Right(10).Bottom(118).Gap(22).
		AlignItems(ui.Center).Children(func() {
		for i, icon := range []*ui.SVG{iconHeart, iconComment, iconStar, iconShare} {
			ui.Row(c.Key("mob-rail-"+strconv.Itoa(i))).Size(34, 34).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(c, icon).Size(27, 27).TextColor(mobRail)
			})
		}
	})
}

// mobileFeedMeta is what the native feed writes over the bottom left: who
// posted it, the title, the description, and the way into the series.
func (a *app) mobileFeedMeta(c *ui.Context, s *hg.Series) {
	ui.Column(c.Key("mob-meta-" + s.ID)).Absolute().Left(16).Right(66).Bottom(24).
		Gap(8).Children(func() {
		if who := mobileFeedBy(s); who != "" {
			ui.Text(c, who).FontSize(14).FontWeight(600).TextColor(mobRail).SingleLine()
		}
		ui.Text(c, s.Title).FontSize(19).FontWeight(600).TextColor(white).MaxLines(2)
		if s.Abstract != "" {
			ui.Text(c, s.Abstract).FontSize(13).TextColor(mobDim).MaxLines(2)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if s.EpisodeCount > 0 {
				mobileFeedChip(c, strconv.Itoa(s.EpisodeCount)+" 集")
			}
			if s.Score != "" {
				mobileFeedChip(c, "评分 "+s.Score)
			}
			ui.Row(c).Padding(13, 6).Radius(14).
				Background(ui.RGBA(255, 255, 255, 0.18)).
				OnClick(func() {
					open := *s
					mob.detail = &open
					c.Invalidate()
				}).Children(func() {
				ui.Text(c, "进剧场").FontSize(12.5).TextColor(white)
			})
		})
	})
}

// mobileFeedBy is the line over the title. The feed's series carry no account,
// so their category, or failing that the source, stands in for one.
func mobileFeedBy(s *hg.Series) string {
	if s.Category != "" {
		return "@" + s.Category
	}
	if len(s.Actors) > 0 {
		return "@" + s.Actors[0]
	}
	return ""
}

func mobileFeedChip(c *ui.Context, text string) {
	ui.Row(c).Padding(10, 5).Radius(13).Background(ui.RGBA(255, 255, 255, 0.14)).
		Children(func() {
			ui.Text(c, text).FontSize(11.5).TextColor(mobRail)
		})
}
