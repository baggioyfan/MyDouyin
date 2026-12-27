package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"douyin/internal/fq"
)

// The phone's 番茄 roots. The backend is the same pure-Go fq.Service the
// desktop reads through, so the phone's pages only hold their own list state
// and draw -- the reader, the shelf and the mall never share a page stack with
// the desktop's fqApp, whose stack is bound to its own window.
//
// Reading progress goes through the desktop's fqRecordReadProgress, so the
// shelf, the hub timeline and the desktop's reader all see the phone's reading
// the way they see the desktop's own.

const (
	mobFQDirPage = 80 // 目录 rows a page shows
)

var (
	mobFQ     mobFQState
	mobFQBook *mobFQBookPage
	mobFQRead *mobFQReadPage
)

// mobFQState is 番茄's root pages' state on the phone.
type mobFQState struct {
	mall       mobList
	mallScroll ui.ScrollState
	shelf      []fq.ShelfItem
	shelfErr   string
	shelfEdit  bool // 管理: a tap on a shelf card takes the book out
}

// mobFQBookPage is the book page the phone pushes over its frame.
type mobFQBookPage struct {
	sourceID, bookID string
	title, cover     string
	detail           *fq.BookDetail
	dir              *fq.Directory
	inShelf          bool
	resume           fq.ShelfItem // the shelf entry's reading spot, if any
	loading, err     string
	msg              string // a one-line word about the batch cache
	gen              int
	dirFrom          int // where the 目录's page starts
}

// chapters returns the list the book page shows: the app channel's directory
// once it has arrived. BookDetail comes from the SSR page, whose chapter list
// marks paid chapters locked behind the web wall (WebSVIP / paid_publication)
// even though the app channel reads every one of them whole; trusting that list
// painted a 锁 on every chapter past the free prefix and made the rows
// unclickable. Before the directory arrives, or if it failed, the detail's own
// list stands in.
func (b *mobFQBookPage) chapters() []fq.ChapterMeta {
	if b.dir != nil && len(b.dir.Chapters) > 0 {
		return b.dir.Chapters
	}
	if b.detail != nil {
		return b.detail.Chapters
	}
	return nil
}

// mobFQReadPage is the reader the phone pushes over the book page.
type mobFQReadPage struct {
	sourceID, bookID    string
	title, author, covr string
	chapters            []fq.ChapterMeta
	cur                 int
	itemID              string
	content             *fq.ChapterContent
	loading, err        string
	dirOpen             bool
	typesetOpen         bool // the 排版 sheet: size, line height, paper, indent
	indentOff           bool // the typography's no-indent option, session-local
	dirFrom             int
	scroll              ui.ScrollState
	dirSC               ui.ScrollState // the sheet's chapter list: swipes here, buttons stay put

	// Paragraph-level progress, the desktop reader's own measures: the page
	// rides in the same shelf entry the desktop keeps, so the two resume at
	// each other's paragraph. paraY is each paragraph's content-space Y as
	// the frame measured it, -1 unknown; pending is the spot a same-chapter
	// reopen restores to before anything else saves over it.
	paraY               []float32
	paraMeasured        bool
	prevScrollY         float32
	pendingPara         int
	pendingRestoreRatio float64
	pendingTries        int
	lastObservedY       float32
	lastMoveAt          time.Time
	dirtyProgress       bool
	lastSavedPara       int
	lastSavedRatio      float64
}

// mobileFQRoot is 番茄's root pages: the shelf, the mall and the shared 我的.
func (a *app) mobileFQRoot(c *ui.Context, key string) {
	switch key {
	case "shelf":
		a.mobileFQShelf(c)
	case "mall":
		a.mobileFQMall(c)
	default:
		a.mobilePlaceholder(c, "番茄 · "+mobileRootLabel(key), "该根页待接")
	}
}

// mobileFQSvc is the service or the word for why there is none.
func (a *app) mobileFQSvc() (*fq.Service, string) {
	f := a.ensureFQ()
	if f == nil || f.svc == nil {
		return nil, fqFirstNonEmpty(f.err, "番茄小说服务未就绪")
	}
	return f.svc, ""
}

// mobileFQItems maps book summaries to the wall's cells. A book's tap opens
// its page, as a drama's cell opens its episode list.
func (a *app) mobileFQItems(books []fq.BookSummary) []mobileItem {
	out := make([]mobileItem, 0, len(books))
	for _, b := range books {
		book := b
		desc := strings.TrimSpace(book.Abstract)
		if book.Category != "" {
			desc = strings.TrimSpace(book.Category + " · " + desc)
		}
		out = append(out, mobileItem{
			key:    "fq-" + fqNormSource(book.SourceID) + "-" + book.BookID,
			cover:  book.CoverURL,
			title:  book.Title,
			desc:   desc,
			author: book.Author,
			open:   func() { a.mobileFQOpenBookPage(book.SourceID, book.BookID, book.Title, book.CoverURL) },
		})
	}
	return out
}

// mobileFQMall is 书城: the recommendation's wall of covers, 换一批 for another
// run. The recommendation has no end to walk to, so a chip asks for the next
// batch instead of a scroll that never stops asking.
func (a *app) mobileFQMall(c *ui.Context) {
	loading, errMsg, items, loaded, more, cursor := mobFQ.mall.snapshot()
	if !loaded && !loading && errMsg == "" {
		mobileFetch(a, &mobFQ.mall, "", a.mobileFQMallPage)
	}
	switch {
	case errMsg != "":
		a.mobileError(c, errMsg, func() {
			mobFQ.mall.reset()
			a.redraw()
		})
		return
	case len(items) == 0:
		a.mobileLoading(c, "正在加载书城…")
		return
	}
	ui.Column(c.Key("mob-fq-mall")).Width(mobContentW()).Grow(1).Children(func() {
		mobileGrid(c, items, a.mobileImages(), &mobFQ.mallScroll, mobCovers34)
		if loading {
			ui.Row(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, "正在加载…").FontSize(mobS(12)).TextColor(pal.muted)
			})
			return
		}
		if more && cursor != "" {
			ui.Row(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Padding(0, 0, mobS(14), 0).
				Children(func() {
					next := cursor
					ui.Row(c).Height(mobS(34)).Padding(mobS(16), mobS(10)).Radius(mobS(mobRadControl)).
						AlignItems(ui.Center).Background(pal.well).OnClick(func() {
						mobileFetchReplacing(a, &mobFQ.mall, next, a.mobileFQMallPage)
						a.redraw()
					}).Children(func() {
						ui.Text(c, "换一批").FontSize(mobS(13)).FontWeight(600).TextColor(pal.strong)
					})
				})
		}
	})
}

// mobileFQMallPage is one page of the recommendation, offset-carried.
func (a *app) mobileFQMallPage(ctx context.Context, cursor string) ([]mobileItem, string, bool, error) {
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		return nil, "", false, fmt.Errorf("%s", notReady)
	}
	off := 0
	if n, err := strconv.Atoi(cursor); err == nil && n > 0 {
		off = n
	}
	p, err := svc.RecommendList(ctx, 20, off)
	if err != nil {
		return nil, "", false, err
	}
	if p == nil {
		return nil, "", false, nil
	}
	next := ""
	if p.HasMore && p.NextOffset > off {
		next = strconv.Itoa(p.NextOffset)
	}
	return a.mobileFQItems(p.Items), next, p.HasMore, nil
}

// mobileFQShelf is 书架: what this device keeps, read fresh from the store
// each time the page is drawn -- the store is local, so the read is cheap.
// A book's tap goes straight into its reader at the spot the shelf keeps.
func (a *app) mobileFQShelf(c *ui.Context) {
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		a.mobileError(c, notReady, func() { a.redraw() })
		return
	}
	mobFQ.shelf = svc.ListShelf()
	im := a.mobileImages()
	if len(mobFQ.shelf) == 0 {
		ui.Column(c.Key("mob-fq-shelf-empty")).Width(mobContentW()).Grow(1).
			AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(10)).Padding(0, mobS(30)).Children(func() {
			ui.Text(c, "书架还是空的").FontSize(mobS(15)).FontWeight(600).TextColor(pal.strong)
			ui.Text(c, "去书城找一本书，点开它的页面加进书架；看过的位置会记在这里。").
				FontSize(mobS(12)).TextColor(pal.muted).TextAlign(ui.Center).MaxLines(3)
		})
		return
	}
	items := make([]mobileItem, 0, len(mobFQ.shelf))
	for _, it := range mobFQ.shelf {
		entry := it
		desc := "还没开始读"
		badge := ""
		if entry.LastTitle != "" {
			desc = entry.LastTitle
			badge = "看到第 " + strconv.Itoa(max(1, entry.LastOrder)) + " 章"
		}
		open := func() {
			a.mobileFQRead(entry.SourceID, entry.BookID, entry.LastItemID, entry.Title, entry.CoverURL)
		}
		// 管理: a tap takes the book out of the shelf (the way the book
		// page's 移出 does), instead of opening it.
		if mobFQ.shelfEdit {
			desc, open = "点按移出书架", func() {
				svc.RemoveFromShelf(entry.SourceID, entry.BookID)
				a.redraw()
			}
		}
		items = append(items, mobileItem{
			key:    "fq-shelf-" + fqNormSource(entry.SourceID) + "-" + entry.BookID,
			cover:  entry.CoverURL,
			title:  entry.Title,
			desc:   desc,
			badge:  badge,
			author: entry.Author,
			open:   open,
		})
	}
	ui.Row(c).Width(mobContentW()).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Grow(1)
		ui.Row(c.Key("mob-fq-shelf-edit")).Height(mobS(30)).Padding(0, mobS(14)).
			Radius(mobS(mobRadChip)).AlignItems(ui.Center).Background(pal.raised).
			OnClick(func() {
				mobFQ.shelfEdit = !mobFQ.shelfEdit
				a.redraw()
			}).Children(func() {
			ui.Text(c, onOff(mobFQ.shelfEdit, "完成", "管理")).FontSize(mobS(12.5)).TextColor(pal.strong)
		})
	})
	mobileGrid(c, items, im, nil, mobCovers34)
}

// mobileFQOpenBookPage pushes the book page and asks the service for the
// detail. One book owns one page: opening it again brings the page to front.
func (a *app) mobileFQOpenBookPage(sourceID, bookID, title, cover string) {
	bookID = strings.TrimSpace(bookID)
	if bookID == "" {
		return
	}
	srcID := fqNormSource(sourceID)
	if mobFQBook != nil && mobFQBook.sourceID == srcID && mobFQBook.bookID == bookID {
		a.redraw()
		return
	}
	mobFQBook = &mobFQBookPage{
		sourceID: srcID,
		bookID:   bookID,
		title:    strings.TrimSpace(title),
		cover:    strings.TrimSpace(cover),
	}
	a.mobileFQLoadBook()
	a.redraw()
}

// mobileFQLoadBook reads the detail and the shelf entry the page shows.
func (a *app) mobileFQLoadBook() {
	b := mobFQBook
	if b == nil {
		return
	}
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		b.loading, b.err = "", notReady
		return
	}
	b.gen++
	gen := b.gen
	b.loading = "正在加载…"
	b.err = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		d, err := svc.BookDetail(ctx, b.sourceID, b.bookID)
		var dir *fq.Directory
		if err == nil {
			// The 目录 under the book comes from the app directory, not the
			// SSR detail's chapter list: the latter carries the web wall's
			// locks on chapters the app channel reads whole.
			dir, _ = svc.Directory(ctx, b.sourceID, b.bookID, false)
		}
		a.post(func() {
			if mobFQBook != b || b.gen != gen {
				return
			}
			b.loading = ""
			if err != nil {
				b.err = err.Error()
			} else {
				b.detail = d
				b.dir = dir
				if d != nil {
					if b.title == "" {
						b.title = d.Title
					}
					if b.cover == "" {
						b.cover = d.CoverURL
					}
				}
				b.inShelf, b.resume = false, fq.ShelfItem{}
				if it, ok := svc.GetShelfItem(b.sourceID, b.bookID); ok {
					b.inShelf = it.InShelf
					b.resume = it
				}
			}
			a.redraw()
		})
	}()
}

// mobileFQToggleShelf adds the book to the shelf or takes it off, as the page's
// one button says.
func (a *app) mobileFQToggleShelf() {
	b := mobFQBook
	if b == nil || b.detail == nil {
		return
	}
	svc, _ := a.mobileFQSvc()
	if svc == nil {
		return
	}
	if b.inShelf {
		_ = svc.RemoveFromShelf(b.sourceID, b.bookID)
		b.inShelf = false
	} else {
		d := b.detail
		_, _ = svc.AddToShelf(fq.ShelfItem{
			BookID:   b.bookID,
			SourceID: b.sourceID,
			Title:    d.Title,
			Author:   d.Author,
			CoverURL: d.CoverURL,
			Category: fqFirstNonEmpty(d.Category, d.CategoryV2),
			InShelf:  true,
		})
		b.inShelf = true
	}
	a.redraw()
}

// mobileFQCacheBook starts or cancels the whole-book batch cache from the
// phone's book page (0.2.96's 批量缓存, as the desktop's does). The chapters
// land in the same offline cache the reader reads when a network fails, and
// the progress and the result live in f.batch, which the page renders.
func (a *app) mobileFQCacheBook(p *mobFQBookPage) {
	svc, notReady := a.mobileFQSvc()
	if notReady != "" || p == nil || p.detail == nil {
		return
	}
	f := a.ensureFQ()
	key := fqBookKey(p.sourceID, p.bookID)
	if f.batch.running {
		if f.batch.bookKey == key {
			a.fqCancelBatchCache()
			return
		}
		p.msg = "已有另一本书正在缓存"
		a.redraw()
		return
	}
	if stats := svc.CacheStats(); !stats.Enabled || stats.LimitBytes <= 0 {
		p.msg = "离线缓存不可用"
		a.redraw()
		return
	}
	srcID, bookID := fqNormSource(p.sourceID), p.bookID
	chapters := append([]fq.ChapterMeta(nil), p.chapters()...)
	ctx, cancel := context.WithCancel(context.Background())
	f.batch.gen++
	gen := f.batch.gen
	f.batch.running, f.batch.bookKey = true, key
	f.batch.sourceID, f.batch.bookID = srcID, bookID
	f.batch.title = fqFirstNonEmpty(p.title, bookID)
	f.batch.cancel = cancel
	f.batch.progress = fq.BatchCacheProgress{Total: len(chapters)}
	p.msg = ""
	go func() {
		res := svc.BatchCacheBook(ctx, srcID, bookID, &fq.Directory{
			BookID: bookID, SourceID: srcID, Chapters: chapters,
		}, f.batch.opts, nil)
		cancel()
		a.post(func() {
			if f.batch.gen != gen {
				return
			}
			f.batch.running, f.batch.cancel = false, nil
			f.batch.progress = res
			a.redraw()
		})
	}()
	a.redraw()
}

// mobileFQCacheRow is the book page's batch-cache line: the word it holds and
// what a tap does while it runs, sits done or waits.
func (a *app) mobileFQCacheRow(c *ui.Context, b *mobFQBookPage) {
	f := a.ensureFQ()
	if f == nil {
		return
	}
	key := fqBookKey(b.sourceID, b.bookID)
	var word, note string
	ink := pal.accent
	switch {
	case f.batch.running && f.batch.bookKey == key:
		pr := f.batch.progress
		word, ink = fmt.Sprintf("缓存中 %d/%d · 点按取消", pr.Done, max(1, pr.Total)), mobDim
	case !f.batch.running && f.batch.bookKey == key && f.batch.progress.Total > 0:
		note = fqBatchSummaryToast(f.batch.progress)
		fallthrough
	default:
		word = "缓存全本（离线可读）"
	}
	ui.Row(c.Key("mob-fq-cache")).Height(mobS(40)).Radius(mobS(10)).AlignItems(ui.Center).
		Justify(ui.Center).Background(pal.well).OnClick(func() {
		a.mobileFQCacheBook(b)
	}).Children(func() {
		ui.Text(c, word).FontSize(mobS(13.5)).FontWeight(600).TextColor(ink).MaxLines(1)
	})
	if note != "" {
		ui.Text(c.Key("mob-fq-cache-note"), note).FontSize(mobS(11.5)).TextColor(mobDim)
	}
	if b.msg != "" {
		ui.Text(c.Key("mob-fq-cache-msg"), b.msg).FontSize(mobS(11.5)).TextColor(mobDim)
	}
}

// mobileFQView draws the book page: cover, words, the shelf button, the read
// button at the spot the shelf keeps, and the 目录.
func (a *app) mobileFQView(c *ui.Context) {
	b := mobFQBook
	im := a.mobileImages()
	ui.Box(c.Key("mob-fq-book")).Width(mobContentW()).Grow(1).Background(mobInk).Children(func() {
		ui.Scroll(c.Key("mob-fq-book-scroll")).Grow(1).TrackScroll(nil).
			Padding(mobS(54), mobS(18), mobS(26), mobS(18)).Gap(mobS(14)).Children(func() {
			switch {
			case b.err != "" && b.detail == nil:
				a.mobileError(c, b.err, func() { a.mobileFQLoadBook(); a.redraw() })
				return
			case b.detail == nil:
				a.mobileLoading(c, fqFirstNonEmpty(b.loading, "正在加载…"))
				return
			}
			d := b.detail
			chapters := b.chapters()
			ui.Row(c).Gap(mobS(14)).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Size(mobS(96), mobS(128)).Radius(mobS(mobRadTile)).Clip().Background(pal.well).Children(func() {
					mobileCoverArt(c, d.CoverURL, d.Title, im, mobS(34))
				})
				ui.Column(c).Grow(1).Gap(mobS(6)).Children(func() {
					ui.Text(c, d.Title).FontSize(mobS(19)).FontWeight(600).TextColor(pal.strong).MaxLines(2)
					if d.Author != "" {
						ui.Text(c, d.Author).FontSize(mobS(13)).TextColor(mobRail).MaxLines(1)
					}
					meta := make([]string, 0, 3)
					if c := fqFirstNonEmpty(d.Category, d.CategoryV2); c != "" {
						meta = append(meta, c)
					}
					if d.ChapterCount > 0 {
						meta = append(meta, strconv.Itoa(d.ChapterCount)+" 章")
					}
					if d.WordCount > 0 {
						meta = append(meta, fqWordCount(d.WordCount))
					}
					if len(meta) > 0 {
						ui.Text(c, strings.Join(meta, " · ")).FontSize(mobS(12)).TextColor(mobDim).MaxLines(1)
					}
				})
			})
			if abs := strings.TrimSpace(d.Abstract); abs != "" {
				ui.Text(c, abs).FontSize(mobS(13)).TextColor(mobRail).MaxLines(6)
			}
			// The two buttons: the shelf, and the read that starts where the
			// shelf left off.
			resumeID := b.resume.LastItemID
			resumeWord := "开始阅读"
			if resumeID != "" {
				resumeWord = "继续阅读"
				if b.resume.LastTitle != "" {
					resumeWord = "继续 · " + b.resume.LastTitle
				}
			} else if len(chapters) > 0 {
				resumeID = chapters[0].ItemID
			}
			ui.Row(c).Gap(mobS(10)).Children(func() {
				ui.Row(c).Height(mobS(42)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					Background(pal.well).OnClick(func() { a.mobileFQToggleShelf() }).Children(func() {
					ink := pal.strong
					word := "加入书架"
					if b.inShelf {
						ink = pal.accent
						word = "已在书架 · 移出"
					}
					ui.Text(c, word).FontSize(mobS(14)).FontWeight(600).TextColor(ink)
				})
				if resumeID != "" {
					id := resumeID
					ui.Row(c).Height(mobS(42)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
						Background(pal.accent).OnClick(func() {
						a.mobileFQRead(b.sourceID, b.bookID, id, b.title, b.cover)
					}).Children(func() {
						ui.Text(c, resumeWord).FontSize(mobS(14)).FontWeight(600).TextColor(white).MaxLines(1)
					})
				}
			})
			a.mobileFQCacheRow(c, b)
			// The 目录: a count and a page of chapters, 更多 asks for the next
			// page -- a long novel's full list is thousands of rows, and a
			// phone draws them a page at a time.
			if n := len(chapters); n > 0 {
				ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Text(c, "目录 · 共 "+strconv.Itoa(n)+" 章").FontSize(mobS(14)).FontWeight(600).TextColor(pal.strong)
				})
				to := min(n, b.dirFrom+mobFQDirPage)
				for i := b.dirFrom; i < to; i++ {
					ch := chapters[i]
					idx := i
					marked := b.resume.LastItemID == ch.ItemID
					ink := onOff(ch.Locked, mobDim, mobRail)
					ui.Row(c.Key("mob-fq-dir-"+strconv.Itoa(idx))).Height(mobS(40)).Padding(mobS(6), mobS(8)).
						Radius(mobS(8)).AlignItems(ui.Center).Gap(mobS(8)).
						OnClick(func() {
							a.mobileFQRead(b.sourceID, b.bookID, ch.ItemID, b.title, b.cover)
						}).Children(func() {
						ui.Text(c, strconv.Itoa(idx+1)).FontSize(mobS(12)).TextColor(mobDim)
						ui.Text(c, ch.Title).FontSize(mobS(13)).TextColor(ink).Grow(1).MaxLines(1)
						if marked {
							ui.Text(c, "读到这里").FontSize(mobS(11)).TextColor(pal.accent)
						} else if ch.Locked {
							ui.Text(c, "锁").FontSize(mobS(11)).TextColor(mobDim)
						}
					})
				}
				if to < n {
					ui.Row(c).Height(mobS(36)).AlignItems(ui.Center).Justify(ui.Center).Radius(mobS(8)).
						Background(pal.well).OnClick(func() {
						b.dirFrom = to
						a.redraw()
					}).Children(func() {
						ui.Text(c, "显示更多（还有 "+strconv.Itoa(n-to)+" 章）").FontSize(mobS(13)).TextColor(mobRail)
					})
				}
			}
		})
	})
}

// mobileFQRead pushes the reader: the book's chapters are read once and held,
// the chapter asked about loaded, the spot the reader opens at found in the
// directory the service keeps.
func (a *app) mobileFQRead(sourceID, bookID, itemID, title, cover string) {
	bookID = strings.TrimSpace(bookID)
	if bookID == "" {
		return
	}
	srcID := fqNormSource(sourceID)
	if mobFQRead != nil && mobFQRead.bookID == bookID && mobFQRead.sourceID == srcID {
		if itemID != "" && itemID != mobFQRead.itemID {
			a.mobileFQReadOpenAt(mobFQRead, itemID)
		}
		a.redraw()
		return
	}
	r := &mobFQReadPage{
		sourceID: srcID,
		bookID:   bookID,
		title:    strings.TrimSpace(title),
		covr:     strings.TrimSpace(cover),
	}
	mobFQRead = r
	a.mobileFQLoadChapters(r)
	a.mobileFQReadOpenAt(r, itemID)
	a.redraw()
}

// mobileFQReadOpenAt reads the chapter asked about, or the first when none was
// named. The reader is r, already the one on top.
func (a *app) mobileFQReadOpenAt(r *mobFQReadPage, itemID string) {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		if r.content != nil {
			return
		}
		if len(r.chapters) > 0 {
			itemID = r.chapters[0].ItemID
		}
	} else {
		for i, ch := range r.chapters {
			if ch.ItemID == itemID {
				r.cur = i
				break
			}
		}
	}
	if itemID == "" || (itemID == r.itemID && r.content != nil) {
		return
	}
	r.itemID = itemID
	a.mobileFQLoadChapter(r)
}

// mobileFQLoadChapters reads the book's directory once per reader.
func (a *app) mobileFQLoadChapters(r *mobFQReadPage) {
	if len(r.chapters) > 0 || r.loading == "dir" {
		return
	}
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		if r.err == "" {
			r.err = notReady
		}
		return
	}
	r.loading = "dir"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		d, err := svc.Directory(ctx, r.sourceID, r.bookID, false)
		a.post(func() {
			if mobFQRead != r {
				return
			}
			r.loading = ""
			if err != nil {
				r.err = err.Error()
			} else if d != nil {
				r.chapters = d.Chapters
				// The chapter asked for may live in the directory that just
				// came: place the reader on it when the first load missed.
				if r.content == nil {
					for i, ch := range d.Chapters {
						if ch.ItemID == r.itemID {
							r.cur = i
							break
						}
					}
				}
			}
			a.redraw()
		})
	}()
}

// mobileFQLoadChapter reads one chapter's paragraphs and notes the spot: the
// reading progress is saved per chapter through the desktop's recorder, so the
// shelf and the hub timeline see the phone's reading too. A book the store has
// no entry for gets one first -- without it the recorder has no title or
// cover to carry into the timeline.
func (a *app) mobileFQLoadChapter(r *mobFQReadPage) {
	svc, notReady := a.mobileFQSvc()
	if svc == nil {
		r.loading, r.err = "", notReady
		a.redraw()
		return
	}
	r.loading = "chapter"
	r.err = ""
	itemID := r.itemID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ch, err := svc.Chapter(ctx, r.sourceID, r.bookID, itemID, false)
		a.post(func() {
			if mobFQRead != r || itemID != r.itemID {
				return
			}
			r.loading = ""
			if err != nil {
				r.err = err.Error()
			} else {
				r.content = ch
				r.scroll = ui.ScrollState{}
				r.paraY, r.paraMeasured, r.prevScrollY = nil, false, 0
				r.dirtyProgress, r.lastObservedY, r.lastMoveAt = false, 0, time.Time{}
				r.pendingPara, r.pendingRestoreRatio, r.pendingTries = -1, -1, 0
				if ch != nil {
					if r.title == "" {
						r.title = ch.BookName
					}
					r.author = fqFirstNonEmpty(r.author, ch.Author)
					if _, ok := svc.GetShelfItem(r.sourceID, r.bookID); !ok {
						_, _ = svc.AddToShelf(fq.ShelfItem{
							BookID:   r.bookID,
							SourceID: r.sourceID,
							Title:    fqFirstNonEmpty(r.title, ch.BookName, "未命名"),
							Author:   fqFirstNonEmpty(r.author, ch.Author),
							CoverURL: r.covr,
						})
					}
					// A reopen of the chapter the shelf is already on restores the
					// saved paragraph -- the spot the desktop reader keeps in the
					// same entry. The chapter's first record carries that spot too,
					// so a quick leave never writes the page back to its top.
					initPara, initRatio := 0, 0.0
					if saved, ok := svc.GetShelfItem(r.sourceID, r.bookID); ok {
						if p, rt := mobileFQArmResume(r, saved, ch.ItemID); p > 0 || rt > 0 {
							initPara = min(p, max(0, len(ch.Paragraphs)-1))
							initRatio = rt
						}
					}
					go a.fqRecordReadProgress(r.sourceID, r.bookID, ch.ItemID, ch.Title, max(1, ch.Order), initPara, initRatio)
				}
			}
			a.redraw()
		})
	}()
}

// mobileFQStep turns the page: the chapter before or after this one.
func (a *app) mobileFQStep(delta int) {
	r := mobFQRead
	if r == nil {
		return
	}
	a.mobileFQCheckpoint(r)
	next := r.cur + delta
	if next < 0 || next >= len(r.chapters) || len(r.chapters) == 0 {
		return
	}
	r.cur = next
	a.mobileFQReadOpenAt(r, r.chapters[next].ItemID)
	a.redraw()
}

// mobileFQArmResume points a reopen of the chapter the shelf sits at at its
// saved paragraph; a fresh chapter leaves the reader alone. It returns the
// spot so the chapter's first record can carry it too.
func mobileFQArmResume(r *mobFQReadPage, saved fq.ShelfItem, itemID string) (para int, ratio float64) {
	if saved.LastItemID != itemID || (saved.ParagraphIndex <= 0 && saved.ScrollOffset <= 0) {
		return 0, 0
	}
	r.pendingPara = max(0, saved.ParagraphIndex)
	r.pendingRestoreRatio = fqClampRatio(saved.ScrollOffset)
	return r.pendingPara, r.pendingRestoreRatio
}

// mobileFQCheckpoint persists the reader's spot the way the desktop's
// fqReaderCheckpoint does: paragraph index and scroll ratio into the same
// shelf entry, so the phone and the desktop resume at each other's
// paragraph. Silent until the page moved or the spot drifted; a restore
// under way is never saved over.
func (a *app) mobileFQCheckpoint(r *mobFQReadPage) {
	if r == nil || r.content == nil || r.err != "" || a.fq == nil || a.fq.svc == nil || !a.fqRecordHistoryEnabled() {
		return
	}
	if r.pendingPara >= 0 || r.pendingRestoreRatio >= 0 {
		return
	}
	paraIdx, ratio := r.currentParagraphIndex(), r.currentScrollRatio()
	if !r.dirtyProgress && paraIdx == r.lastSavedPara && math.Abs(ratio-r.lastSavedRatio) < 0.005 {
		return
	}
	a.fqRecordReadProgress(r.sourceID, r.bookID, r.itemID, r.content.Title, max(1, r.content.Order), paraIdx, ratio)
	r.lastSavedPara, r.lastSavedRatio = paraIdx, ratio
	r.dirtyProgress = false
}

// currentScrollRatio is how far into the chapter the page sits, 0..1.
func (r *mobFQReadPage) currentScrollRatio() float64 {
	if r.scroll.MaxY <= 0.5 {
		return 0
	}
	return fqClampRatio(float64(r.scroll.Y) / float64(r.scroll.MaxY))
}

// currentParagraphIndex is the paragraph at the page's top: the measured
// paragraph Ys when they are in, else the scroll ratio's share of the
// chapter, the way the desktop's reader falls back.
func (r *mobFQReadPage) currentParagraphIndex() int {
	if r.content == nil || len(r.content.Paragraphs) == 0 {
		return 0
	}
	n := len(r.content.Paragraphs)
	if r.paraMeasured && len(r.paraY) == n {
		probe := r.scroll.Y + mobS(24)
		best := -1
		for i, y := range r.paraY {
			if y < 0 {
				continue
			}
			if y <= probe {
				best = i
			} else if best >= 0 {
				break
			}
		}
		if best >= 0 {
			return best
		}
	}
	if r.scroll.MaxY <= 0.5 {
		return 0
	}
	idx := int(math.Round(r.currentScrollRatio() * float64(n-1)))
	return max(0, min(n-1, idx))
}

// mobileFQView draws the reader over the book page: a paper page, the chapter
// above it, the chapter's paragraphs, and the bar that turns pages, sizes the
// words and opens the 目录.
func (a *app) mobileFQReadView(c *ui.Context) {
	r := mobFQRead
	// The reader's colors follow the paper theme the desktop keeps: 跟随
	// stands on the phone's own paper, the other four are the desktop's
	// swatches verbatim, so a theme picked at the desk reads the same here.
	base := palette{
		bg:       ui.RGBA(0xF7, 0xF5, 0xF0, 1),
		raised:   ui.RGBA(0xF2, 0xEF, 0xE9, 1),
		popover:  ui.RGBA(0xFC, 0xFB, 0xF8, 1),
		text:     ui.RGBA(0x30, 0x30, 0x30, 1),
		strong:   ui.RGBA(0x16, 0x14, 0x12, 1),
		muted:    ui.RGBA(0x8A, 0x86, 0x7E, 1),
		faint:    ui.RGBA(0x96, 0x8F, 0x86, 1),
		hairline: ui.RGBA(0, 0, 0, 0.08),
	}
	rp := fqReaderPaletteFor(a.fqPaperThemeValue(), base)
	paper, ink, dim, line := rp.bg, rp.text, rp.muted, rp.hairline
	// The typography the desktop reader keeps: its size and line height, so
	// a book set up on the desk reads the same on the bus.
	fontSize := mobS(float32(a.fqFontSizeValue()))
	lineH := a.fqLineHeightFloat()
	// The listen session's clock: errors surface, a chapter's end walks on,
	// and the running voice asks for its next frame -- the xm view's loop.
	if mobFQL.on {
		a.mobileFQListenTick()
		if mobileFQListenPlaying() || mobFQL.loading {
			c.After(250 * time.Millisecond)
		}
	}
	ui.Column(c.Key("mob-fq-read")).Width(mobContentW()).Grow(1).Background(paper).Children(func() {
		// A pending restore applies once the scroll has laid out: the saved
		// ratio first, the measured paragraph's Y when the frame has one, and
		// the paragraph's share of the chapter as the last resort -- the same
		// order the desktop's reader falls back in. One frame more may pass
		// before the measurements land.
		if r.content != nil && !r.dirOpen && (r.pendingPara >= 0 || r.pendingRestoreRatio >= 0) {
			if r.scroll.MaxY > 0.5 {
				if r.pendingRestoreRatio < 0 && r.pendingPara > 0 && !r.paraMeasured && r.pendingTries < 2 {
					r.pendingTries++
					c.AnimationFrame()
				} else {
					var target float32
					switch {
					case r.pendingRestoreRatio > 0:
						target = float32(r.pendingRestoreRatio) * r.scroll.MaxY
					case r.pendingPara >= 0 && r.paraMeasured && r.pendingPara < len(r.paraY) && r.paraY[r.pendingPara] >= 0:
						target = r.paraY[r.pendingPara] - mobS(20)
					case r.pendingPara > 0 && len(r.content.Paragraphs) > 1:
						target = float32(r.pendingPara) / float32(len(r.content.Paragraphs)-1) * r.scroll.MaxY
					}
					r.scroll.Y = max(float32(0), min(r.scroll.MaxY, target))
					r.lastObservedY = r.scroll.Y
					r.dirtyProgress = false
					r.pendingPara, r.pendingRestoreRatio, r.pendingTries = -1, -1, 0
				}
			} else {
				// Not laid out yet, or a chapter that fits one screen: the
				// page has nowhere to go, so the spot is the top.
				r.pendingTries++
				if r.pendingTries < 3 {
					c.AnimationFrame()
				} else {
					r.scroll.Y = 0
					r.lastObservedY = 0
					r.dirtyProgress = false
					r.pendingPara, r.pendingRestoreRatio, r.pendingTries = -1, -1, 0
				}
			}
		}
		// The desktop's debounced checkpoint: note that the page moved, and
		// once the finger rests, save the spot -- paragraph and ratio -- into
		// the shelf entry the desktop reads back.
		if r.content != nil && r.err == "" && !r.dirOpen && r.pendingPara < 0 && r.pendingRestoreRatio < 0 {
			now := c.Now()
			if now.IsZero() {
				now = time.Now()
			}
			if math.Abs(float64(r.scroll.Y-r.lastObservedY)) > 1 {
				r.lastObservedY = r.scroll.Y
				r.lastMoveAt = now
				r.dirtyProgress = true
			}
			if r.dirtyProgress {
				elapsed := now.Sub(r.lastMoveAt)
				if elapsed >= fqProgressDebounce {
					a.mobileFQCheckpoint(r)
				} else {
					c.After(fqProgressDebounce - elapsed)
				}
			}
		}
		// The chapter's own line, the back mark floating at its left. The
		// listen player owns the whole page while it is open: its own header
		// and console replace this line and the bar below.
		if !(mobFQL.on && mobFQL.open) {
			ui.Row(c).Width(mobContentW()).Height(mobS(46)).Padding(0, mobS(44)).
				AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Column(c).AlignItems(ui.Center).Gap(mobS(1)).Children(func() {
					ui.Text(c, fqFirstNonEmpty(r.title, "番茄小说")).FontSize(mobS(11)).TextColor(dim).MaxLines(1)
					title := "加载中…"
					if ch := r.content; ch != nil {
						title = ch.Title
					}
					ui.Text(c, title).FontSize(mobS(13)).FontWeight(600).TextColor(ink).MaxLines(1)
				})
			})
		}
		// The page's middle: the chapter's paragraphs, or the 目录 / 排版 /
		// 听书 sheet when one is open -- the sheets take the body's slot
		// rather than stacking under the bar, so one back-ish tap returns.
		switch {
		case mobFQL.on && mobFQL.open:
			ui.Box(c.Key("mob-fq-listen-slot")).Width(mobContentW()).Grow(1).Children(func() {
				a.mobileFQListenView(c, ink, dim)
			})
		case r.dirOpen:
			ui.Box(c.Key("mob-fq-dir-slot")).Width(mobContentW()).Grow(1).Children(func() {
				a.mobileFQDirSheet(c, r, ink, dim)
			})
		case r.typesetOpen:
			ui.Box(c.Key("mob-fq-typeset-slot")).Width(mobContentW()).Grow(1).Children(func() {
				a.mobileFQTypesetSheet(c, r, rp, ink, dim)
			})
		default:
			sc := ui.Scroll(c.Key("mob-fq-read-body")).Width(mobContentW()).Grow(1).TrackScroll(&r.scroll).
				Padding(mobS(8), mobS(22), mobS(30), mobS(22)).Gap(mobS(14))
			var scrollTop float32
			hasTop := false
			if sb := sc.Bounds(); sb.H > 0 {
				scrollTop, hasTop = sb.Y, true
			}
			sc.Children(func() {
				switch {
				case r.err != "":
					ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Gap(mobS(8)).Children(func() {
						ui.Text(c, r.err).FontSize(mobS(13)).TextColor(ink).TextAlign(ui.Center).MaxLines(4)
						ui.Row(c).Height(mobS(34)).Padding(mobS(16), mobS(8)).Radius(mobS(mobRadControl)).
							AlignItems(ui.Center).Background(line).OnClick(func() {
							a.mobileFQLoadChapter(r)
						}).Children(func() {
							ui.Text(c, "重试").FontSize(mobS(13)).TextColor(ink)
						})
					})
				case r.content == nil:
					ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Text(c, "正在加载本章…").FontSize(mobS(13)).TextColor(dim)
					})
				default:
					// The paragraphs, measured as they draw: their content-space
					// Y is what a checkpoint and a restore locate a paragraph by,
					// the desktop reader's own measure.
					n := len(r.content.Paragraphs)
					if len(r.paraY) != n {
						r.paraY = make([]float32, n)
						for i := range r.paraY {
							r.paraY[i] = -1
						}
						r.paraMeasured = false
					}
					measured := false
					for i, p := range r.content.Paragraphs {
						if strings.TrimSpace(p) == "" {
							continue
						}
						body := p
						// The desktop reader's CJK indent: paragraphs open with
						// two ideographic spaces unless the sheet turns it off.
						if !r.indentOff && fqNeedsIndent(p) {
							body = "　　" + p
						}
						t := ui.Text(c.Key("mob-fq-p-"+strconv.Itoa(i)), body).FontSize(fontSize).
							LineHeight(lineH).TextColor(ink)
						if hasTop {
							if pb := t.Bounds(); pb.H > 0 {
								r.paraY[i] = pb.Y - scrollTop + r.prevScrollY
								measured = true
							}
						}
					}
					if measured {
						r.paraMeasured = true
					}
					r.prevScrollY = r.scroll.Y
				}
			})
		}
		// The bar: turn the page, open the 目录, size the words.
		if !(mobFQL.on && mobFQL.open) {
			ui.Row(c).Width(mobContentW()).Height(mobS(50)).Padding(0, mobS(8)).Background(paper).
				AlignItems(ui.Center).Children(func() {
				ui.Row(c).Height(mobS(44)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					OnClick(func() { a.mobileFQStep(-1) }).Children(func() {
					ui.Text(c, "上一章").FontSize(mobS(13)).TextColor(onOff(r.cur > 0, ink, dim))
				})
				ui.Row(c).Height(mobS(44)).Width(mobS(58)).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					OnClick(func() {
						// Opening lands on the page the current chapter lives on,
						// with the list wound to its top: the marked row shows
						// before any swipe.
						if !r.dirOpen {
							r.dirOpen = true
							r.typesetOpen = false
							r.dirFrom = (r.cur / mobFQDirPage) * mobFQDirPage
							r.dirSC.Y = 0
						} else {
							r.dirOpen = false
						}
						a.redraw()
					}).Children(func() {
					ui.Text(c, "目录").FontSize(mobS(13)).TextColor(ink)
				})
				// The 排版 mark: the desktop typography's sheet -- size, line
				// height, paper theme, indent -- over the page.
				ui.Row(c).Height(mobS(44)).Width(mobS(46)).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					OnClick(func() {
						r.typesetOpen = !r.typesetOpen
						if r.typesetOpen {
							r.dirOpen = false
						}
						a.redraw()
					}).Children(func() {
					ui.Text(c, "排版").FontSize(mobS(13)).TextColor(onOff(r.typesetOpen, ui.Hex("#C8554A"), ink))
				})
				// The 听书 mark: the chapter the reader sits on starts speaking.
				ui.Row(c).Height(mobS(44)).Width(mobS(46)).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					OnClick(func() { a.mobileFQListenStart() }).Children(func() {
					ui.Row(c).Gap(mobS(3)).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, xmIconHeadphones).Size(mobS(12), mobS(12)).
							TextColor(onOff(mobFQL.on, ui.Hex("#C8554A"), ink))
						ui.Text(c, "听书").FontSize(mobS(13)).
							TextColor(onOff(mobFQL.on, ui.Hex("#C8554A"), ink))
					})
				})
				ui.Row(c).Height(mobS(44)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					OnClick(func() { a.mobileFQStep(1) }).Children(func() {
					ui.Text(c, "下一章").FontSize(mobS(13)).TextColor(onOff(r.cur < len(r.chapters)-1, ink, dim))
				})
			})
		}
		// The voice's strip: the chapter on it, and its run mark.
		a.mobileFQListenMiniBar(c, ink, dim)
	})
}

// mobileFQDirSheet is the reader's 目录: the header and the page buttons sit
// fixed at the sheet's ends, and the chapter rows between them scroll -- a
// page of eighty runs past one screen, and without a scroll of their own the
// buttons sat below the fold, out of sight and out of reach.
func (a *app) mobileFQDirSheet(c *ui.Context, r *mobFQReadPage, ink, dim ui.Color) {
	n := len(r.chapters)
	ui.Column(c.Key("mob-fq-dir-body")).Width(mobContentW()).Grow(1).Padding(mobS(10), mobS(16), mobS(10), mobS(16)).Gap(mobS(8)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, "目录"+onOff(n > 0, " · 共 "+strconv.Itoa(n)+" 章", "")).FontSize(mobS(14)).FontWeight(600).TextColor(ink)
			ui.Row(c).Height(mobS(28)).Padding(mobS(10), mobS(6)).Radius(mobS(mobRadChip)).Background(ui.RGBA(0, 0, 0, 0.06)).
				AlignItems(ui.Center).OnClick(func() { r.dirOpen = false; a.redraw() }).Children(func() {
				ui.Text(c, "关闭").FontSize(mobS(12)).TextColor(dim)
			})
		})
		switch {
		case n == 0 && r.err != "":
			ui.Text(c, r.err).FontSize(mobS(12)).TextColor(dim).MaxLines(3)
		case n == 0:
			ui.Text(c, "正在加载目录…").FontSize(mobS(12)).TextColor(dim)
		default:
			from := min(r.dirFrom, max(0, n-1))
			to := min(n, from+mobFQDirPage)
			ui.Scroll(c.Key("mob-fq-dir-scroll")).Grow(1).TrackScroll(&r.dirSC).
				Gap(mobS(2)).Children(func() {
				for i := from; i < to; i++ {
					ch := r.chapters[i]
					idx := i
					on := idx == r.cur
					ui.Row(c.Key("mob-fq-dir-row-"+strconv.Itoa(idx))).Height(mobS(38)).Padding(mobS(4), mobS(6)).
						Radius(mobS(8)).AlignItems(ui.Center).Gap(mobS(8)).
						OnClick(func() {
							r.dirOpen = false
							r.cur = idx
							a.mobileFQReadOpenAt(r, ch.ItemID)
							a.redraw()
						}).Children(func() {
						ui.Text(c, strconv.Itoa(idx+1)).FontSize(mobS(11)).TextColor(onOff(on, ink, dim))
						ui.Text(c, ch.Title).FontSize(mobS(13)).TextColor(onOff(on, ink, dim)).Grow(1).MaxLines(1)
						if ch.Locked {
							ui.Text(c, "锁").FontSize(mobS(11)).TextColor(dim)
						}
					})
				}
			})
			ui.Row(c).Height(mobS(40)).Gap(mobS(10)).AlignItems(ui.Center).Children(func() {
				prev := from > 0
				ui.Row(c).Height(mobS(36)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					Background(ui.RGBA(0, 0, 0, 0.06)).OnClick(func() {
					if prev {
						r.dirFrom = max(0, from-mobFQDirPage)
						r.dirSC.Y = 0
						a.redraw()
					}
				}).Children(func() {
					ui.Text(c, "上一页").FontSize(mobS(13)).TextColor(onOff(prev, ink, dim))
				})
				next := to < n
				ui.Row(c).Height(mobS(36)).Grow(1).Radius(mobS(10)).AlignItems(ui.Center).Justify(ui.Center).
					Background(ui.RGBA(0, 0, 0, 0.06)).OnClick(func() {
					if next {
						r.dirFrom = to
						r.dirSC.Y = 0
						a.redraw()
					}
				}).Children(func() {
					ui.Text(c, "下一页").FontSize(mobS(13)).TextColor(onOff(next, ink, dim))
				})
			})
		}
	})
}

// fqWordCount says a book's size the way a bookstore's card does.
func fqWordCount(n int64) string {
	switch {
	case n >= 100_000_000:
		return strconv.FormatFloat(float64(n)/100_000_000, 'f', 1, 64) + " 亿字"
	case n >= 10_000:
		return strconv.FormatFloat(float64(n)/10_000, 'f', 1, 64) + " 万字"
	default:
		return strconv.FormatInt(n, 10) + " 字"
	}
}

// mobileFQTypesetSheet is the reader's 排版 sheet, the desktop typography
// popover's phone shape: the size stepper, the line-height slider, the five
// paper swatches and the indent toggle. Every change writes the desktop's
// own settings fields and saves them, so desk and phone read the same book
// dressed alike.
func (a *app) mobileFQTypesetSheet(c *ui.Context, r *mobFQReadPage, rp fqReaderPalette, ink, dim ui.Color) {
	size := a.fqFontSizeValue()
	linePct := a.fqLineHeightPctValue()
	theme := a.fqPaperThemeValue()
	ui.Column(c.Key("mob-fq-typeset")).Width(mobContentW()).Grow(1).Padding(mobS(12), mobS(18), mobS(16), mobS(18)).
		Gap(mobS(16)).Background(rp.bg).Children(func() {
		ui.Row(c.Key("mob-fq-ts-head")).Width(mobContentW() - mobS(36)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "排版").FontSize(mobS(15)).FontWeight(700).TextColor(ink)
			ui.Spacer(c)
			ui.Row(c.Key("mob-fq-ts-close")).Height(mobS(30)).Padding(0, mobS(12)).Radius(mobS(mobRadChip)).
				AlignItems(ui.Center).Background(rp.hairline).OnClick(func() {
				r.typesetOpen = false
				a.redraw()
			}).Children(func() {
				ui.Text(c, "关闭").FontSize(mobS(12.5)).TextColor(dim)
			})
		})
		// The size stepper, the desktop's own bounds.
		ui.Row(c.Key("mob-fq-ts-size")).Width(mobContentW() - mobS(36)).Gap(mobS(10)).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "字号").FontSize(mobS(13)).TextColor(ink).Grow(1)
			ui.Row(c.Key("mob-fq-ts-minus")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
				Justify(ui.Center).Background(rp.hairline).OnClick(func() {
				a.fqFontSize = clampFQFontSize(size - fqFontStep)
				a.saveSettings()
				a.redraw()
			}).Children(func() {
				ui.Text(c, "A-").FontSize(mobS(13)).TextColor(ink)
			})
			ui.Text(c, strconv.Itoa(size)).FontSize(mobS(14)).FontWeight(600).TextColor(ink).Width(mobS(30)).
				TextAlign(ui.Center)
			ui.Row(c.Key("mob-fq-ts-plus")).Size(mobS(34), mobS(34)).Radius(mobS(mobRadControl)).AlignItems(ui.Center).
				Justify(ui.Center).Background(rp.hairline).OnClick(func() {
				a.fqFontSize = clampFQFontSize(size + fqFontStep)
				a.saveSettings()
				a.redraw()
			}).Children(func() {
				ui.Text(c, "A+").FontSize(mobS(13)).TextColor(ink)
			})
		})
		// The line-height slider, the desktop's 1.30..2.40 range.
		ui.Column(c.Key("mob-fq-ts-line")).Width(mobContentW() - mobS(36)).Gap(mobS(6)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "行距").FontSize(mobS(13)).TextColor(ink).Grow(1)
				ui.Text(c, fmt.Sprintf("%.2f", float64(linePct)/100)).FontSize(mobS(12.5)).TextColor(dim)
			})
			v := float64(linePct)
			if ui.Slider(c.Key("mob-fq-ts-line-bar"), &v, fqMinLineHeightPct, fqMaxLineHeightPct).
				Step(5).FillWidth().Label("阅读行距").Changed() {
				a.fqLineHeightPct = clampFQLineHeightPct(int(math.Round(v)))
				a.saveSettings()
				a.redraw()
			}
		})
		// The paper swatches, the desktop's five.
		ui.Column(c.Key("mob-fq-ts-paper")).Width(mobContentW() - mobS(36)).Gap(mobS(8)).Children(func() {
			ui.Text(c, "纸张主题").FontSize(mobS(13)).TextColor(ink)
			ui.Row(c).Gap(mobS(10)).Children(func() {
				for _, sw := range fqReaderThemeSwatches {
					sw := sw
					on := normalizeFQPaperTheme(theme) == sw.value
					ui.Column(c.Key("mob-fq-ts-sw-" + sw.value)).Width(mobS(52)).Gap(mobS(4)).AlignItems(ui.Center).
						OnClick(func() {
							a.fqPaperTheme = sw.value
							a.saveSettings()
							a.redraw()
						}).Children(func() {
						ui.Box(c).Size(mobS(44), mobS(30)).Radius(mobS(8)).
							Background(sw.swatch).Border(1, onOff(on, ui.Hex("#C8554A"), ui.Color{})).Children(func() {
							ui.Text(c, "字").FontSize(mobS(11)).TextColor(sw.ink)
						})
						ui.Text(c, sw.label).FontSize(mobS(10.5)).
							TextColor(onOff(on, ui.Hex("#C8554A"), dim))
					})
				}
			})
		})
		// The indent toggle, the desktop's own paragraph habit.
		ui.Row(c.Key("mob-fq-ts-indent")).Width(mobContentW() - mobS(36)).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Gap(mobS(1)).Children(func() {
				ui.Text(c, "段落缩进").FontSize(mobS(13)).TextColor(ink)
				ui.Text(c, "中文段落开头空两格").FontSize(mobS(11)).TextColor(dim)
			})
			on := !r.indentOff
			ui.Box(c.Key("mob-fq-ts-indent-sw")).Size(mobS(44), mobS(24)).Radius(mobS(mobRadChip)).
				Background(onOff(on, ui.Hex("#C8554A"), rp.hairline)).OnClick(func() {
				r.indentOff = !r.indentOff
				a.redraw()
			}).Children(func() {
				ui.Row(c.Key("mob-fq-ts-indent-knob")).Size(mobS(18), mobS(18)).Radius(mobS(mobRadBadge)).
					Absolute().Top(mobS(3)).Left(onOff(on, mobS(23), mobS(3))).
					Background(ui.RGBA(255, 255, 255, 0.95))
			})
		})
	})
}
