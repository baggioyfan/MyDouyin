package app

import (
	"testing"

	"douyin/internal/plugin"
)

// TestMobileDPBoardSplitsKindsAndWordsEachCell pins the board 懂片帝's variety
// shows need: the plugin hands back one flat list of 正片 and 纯享/加更 clips,
// every entry numbered by its 期数 -- so 第2期 上 and 第2期 下 both say 2, clips
// often carry no number, and two clips can share a day. Drawn as one grid that
// list reads as a run of repeated numbers (2026-12-11). The checks are the three
// things that fix it: one card per kind with 正片 first, cells in the order they
// aired, and no two cells in a card reading alike.
func TestMobileDPBoardSplitsKindsAndWordsEachCell(t *testing.T) {
	eps := []plugin.EpisodeItem{
		{ID: "x1", Track: "extras", Number: 2, Title: "2026-10-17 第2期 上 二指追击战纯享"},
		{ID: "x2", Track: "extras", Number: 2, Title: "2026-10-17 第2期 上 牦牛接话王纯享"},
		{ID: "m2b", Track: "main", Number: 2, Title: "2026-10-18 第2期 下 正片"},
		{ID: "r1", Track: "extras", Title: "2026-09-05 回顾特辑"},
		{ID: "m1a", Track: "main", Number: 1, Title: "2026-10-10 第1期 上 正片"},
		{ID: "m1b", Track: "main", Number: 1, Title: "2026-10-11 第1期 下 正片"},
	}
	groups := mobileDPBoard(eps)
	if len(groups) != 2 || groups[0].track != "main" || groups[1].track != "extras" {
		t.Fatalf("want 正片 card then 纯享 card, got %+v", groups)
	}

	main := groups[0]
	if main.label != "正片" || main.note != "共 3 集" {
		t.Fatalf("unexpected 正片 heading: %q %q", main.label, main.note)
	}
	if want := []string{"m1a", "m1b", "m2b"}; !mobileDPBoardIDs(eps, main.eps, want) {
		t.Fatalf("正片 not in broadcast order: %v", main.eps)
	}
	if want := []string{"1上", "1下", "2下"}; !mobileDPBoardWords(main.words, want) {
		t.Fatalf("正片 cells = %v, want %v", main.words, want)
	}

	extras := groups[1]
	if extras.label != "纯享 · 加更" || extras.note != "共 3 条" {
		t.Fatalf("unexpected 纯享 heading: %q %q", extras.label, extras.note)
	}
	if want := []string{"r1", "x1", "x2"}; !mobileDPBoardIDs(eps, extras.eps, want) {
		t.Fatalf("纯享 not in broadcast order: %v", extras.eps)
	}
	if want := []string{"09-05", "2上", "2上·2"}; !mobileDPBoardWords(extras.words, want) {
		t.Fatalf("纯享 cells = %v, want %v", extras.words, want)
	}

	// The drawer repeats the page's words, and knows where the tapped episode
	// sits among them.
	saved := mobDP
	t.Cleanup(func() { mobDP = saved })
	mobDP.eps, mobDP.groups = eps, groups
	a := &app{}
	refs, at := a.mobileDPRefs(0) // x1: the first clip
	if len(refs) != 6 {
		t.Fatalf("drawer should list all six cells, got %d", len(refs))
	}
	if at != 4 || refs[at].label != "2上" {
		t.Fatalf("clip x1 sits at %d (%q), want 4 (2上)", at, refs[at].label)
	}
	if refs[0].label != "1上" || refs[len(refs)-1].label != "2上·2" {
		t.Fatalf("drawer order = %q…%q, want 1上…2上·2", refs[0].label, refs[len(refs)-1].label)
	}
}

// TestMobileDPBoardLineOnlyWhenMoreThanOneKind keeps a drama's page as it was:
// one kind of episode keeps the plugin's own 更新至 N 集 line, not a heading.
func TestMobileDPBoardLineOnlyWhenMoreThanOneKind(t *testing.T) {
	drama := mobileDPBoard([]plugin.EpisodeItem{
		{ID: "e1", Track: "main", Number: 1, Title: "第1集"},
		{ID: "e2", Track: "main", Number: 2, Title: "第2集"},
	})
	if len(drama) != 1 || drama[0].words[0] != "1" || drama[0].words[1] != "2" {
		t.Fatalf("unexpected drama board: %+v", drama)
	}
	if line := mobileDPBoardLine(drama); line != "" {
		t.Fatalf("a single kind should keep the plugin's own count, got %q", line)
	}
	mixed := append(drama, mobDPEpGroup{track: "extras", label: "纯享 · 加更", note: "共 101 条"})
	if line := mobileDPBoardLine(mixed); line != "正片 2 集 · 纯享 · 加更 101 条" {
		t.Fatalf("mixed line = %q", line)
	}
	if got := mobileDPEpSub(plugin.EpisodeItem{Title: "2026-10-17 第2期 上 正片"}); got != "第2期 上 正片" {
		t.Fatalf("sub = %q, want the title without its date", got)
	}
	if got := mobileDPEpSub(plugin.EpisodeItem{Number: 4, Title: "20261024"}); got != "第 4 集" {
		t.Fatalf("sub = %q, want 第 4 集", got)
	}
}

func mobileDPBoardIDs(eps []plugin.EpisodeItem, at []int, want []string) bool {
	if len(at) != len(want) {
		return false
	}
	for i, idx := range at {
		if eps[idx].ID != want[i] {
			return false
		}
	}
	return true
}

func mobileDPBoardWords(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestMobileDPLineChipsFoldAndMark pins what the detail page's 播放源 card shows:
// the plugin can list one provider and label twice (两条金鹰资源), which is one
// route to the viewer, and the chip to mark is the viewer's pick when this 集
// carries it, otherwise the first line -- the plugin sorts them by preference.
func TestMobileDPLineChipsFoldAndMark(t *testing.T) {
	lines := []plugin.LineOption{
		{ID: "a", ProviderID: "official-v", Label: "1080P-官方V"},
		{ID: "b", ProviderID: "jinying", Label: "金鹰资源"},
		{ID: "c", ProviderID: "jinying", Label: "金鹰资源"},
		{ID: "d", ProviderID: "hongniu", Label: "红牛资源"},
	}
	chips := mobileDPLineChips(lines)
	if len(chips) != 3 {
		t.Fatalf("两条同名线路应折成一个：%v", chips)
	}
	mobDP.prov = ""
	if got := mobileDPLineActive(chips); got != 0 {
		t.Fatalf("没选过线路时应落在第一条，得到 %d", got)
	}
	mobDP.prov = "hongniu"
	if got := mobileDPLineActive(chips); got != 2 {
		t.Fatalf("选过红牛资源应标它，得到 %d", got)
	}
	mobDP.prov = "maotai" // 这一集没有这条线路
	if got := mobileDPLineActive(chips); got != 0 {
		t.Fatalf("这一集没有的线路应回落到第一条，得到 %d", got)
	}
	mobDP.prov = ""
}

// TestMobileDPEpNameShapes pins where a 集's name comes from. 懂片帝's title is
// the whole name, raw -- three shapes of it -- and both the cell that opens a 集
// and the line the player writes under the title are made from that one field:
// "2026-10-10 第1期 上 正片" drops its date, "第2期 上 二指追击战纯享" is kept,
// and "第20261205舞台纯享版第3期" writes its eight-digit 期 as 12-05 instead of
// reaching the player as 第20261205… (2026-12-11).
func TestMobileDPEpNameShapes(t *testing.T) {
	dated := plugin.EpisodeItem{Number: 1, Title: "2026-10-10 第1期 上 正片"}
	if got := mobileDPEpSub(dated); got != "第1期 上 正片" {
		t.Fatalf("日期在前的名字应为 第1期 上 正片，得到 %q", got)
	}
	if got := mobileDPEpWord(dated, 1); got != "1上" {
		t.Fatalf("格子应为 1上，得到 %q", got)
	}

	plain := plugin.EpisodeItem{Number: 2, Title: "第2期 上 二指追击战纯享"}
	if got := mobileDPEpSub(plain); got != "第2期 上 二指追击战纯享" {
		t.Fatalf("只有期号的名字应原样保留，得到 %q", got)
	}

	inner := plugin.EpisodeItem{Title: "第20261205舞台纯享版第3期"}
	if got := mobileDPEpSub(inner); got != "12-05 舞台纯享版第3期" {
		t.Fatalf("期号里带日期的名字应写成 12-05 舞台纯享版第3期，得到 %q", got)
	}
	if got := mobileDPEpWord(inner, 7); got != "12-05" {
		t.Fatalf("这种集的格子应为 12-05，得到 %q", got)
	}
}
