package app

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// wallView is a poster wall in a window the size of a phone's: the switch on
// its line, the wall under it. The app's own settings file is stood aside so a
// tap writes nothing.
func wallView(a *app, items []mobileItem) func(c *ui.Context) {
	return func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.mobileHGWallToggle(c)
			a.mobileHGWall(c, items, nil, nil)
		})
	}
}

func wallItems(n int) []mobileItem {
	items := make([]mobileItem, n)
	for i := range items {
		items[i] = mobileItem{
			key:    fmt.Sprintf("wall-%d", i),
			title:  fmt.Sprintf("第 %d 部短剧", i+1),
			desc:   "简介一行",
			badge:  "24 集",
			author: "@都市",
		}
	}
	return items
}

// TestMobileHGWallToggleRemembersTheList pins the wall's switch (#689): a tap
// takes the wall between the poster grid and the compact list, and the choice
// is written to the settings, so the next launch opens the wall as it was left.
func TestMobileHGWallToggleRemembersTheList(t *testing.T) {
	prevCompact := (&app{}).hgCompactList
	file := filepath.Join(t.TempDir(), "settings.json")
	t.Cleanup(func() { (&app{}).hgCompactList = prevCompact })

	a := &app{settingsFile: file}
	a.loadSettings(file)
	if a.hgCompactList {
		t.Fatal("the wall started on the list, want the grid")
	}

	mob.w, mob.h = 393, 852
	items := wallItems(4)
	tt := ui.NewTester(wallView(a, items), 393, 852)
	tt.Frame()
	if !tt.HasText("列表") || tt.HasText("网格") {
		t.Fatalf("the switch reads %q, want 列表", tt.Texts())
	}

	// A tap takes the wall to the compact list and says 网格 where a tap
	// would take it back.
	if err := tt.Click("列表"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.hgCompactList {
		t.Fatal("the tap left the wall on the grid")
	}
	if !tt.HasText("网格") || tt.HasText("列表") {
		t.Fatalf("the switch reads %q after the tap, want 网格", tt.Texts())
	}

	// The choice is the settings' (the toggle itself writes on the 1.5s
	// debounce; the test flushes at once): a fresh app reads it off the file.
	if err := a.flushSettings(); err != nil {
		t.Fatal(err)
	}
	b := &app{settingsFile: file}
	b.loadSettings(file)
	if !b.hgCompactList {
		t.Fatal("the settings lost the list: the next launch would open the grid")
	}

	// A tap on 网格 takes the wall back.
	if err := tt.Click("网格"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.hgCompactList || !tt.HasText("列表") {
		t.Fatalf("the way back left the switch at %q, wall list=%v", tt.Texts(), a.hgCompactList)
	}
}

// TestMobileHGWallListPinsTheShape pins what the compact list keeps: one drama
// a row, the same 3:4 cover the grid draws, and the words the poster cannot
// say -- badge, who made it, the abstract -- beside it.
func TestMobileHGWallListPinsTheShape(t *testing.T) {
	prevCompact, prevW, prevH := (&app{}).hgCompactList, mob.w, mob.h
	t.Cleanup(func() {
		(&app{}).hgCompactList = prevCompact
		mob.w, mob.h = prevW, prevH
	})
	a := &app{}
	a.hgCompactList = true
	mob.w, mob.h = 393, 852

	items := wallItems(3)
	tt := ui.NewTester(wallView(a, items), 393, 852)
	tt.Frame()
	// Each drama's own words are on its row: the title, the count, the maker,
	// the abstract, joined by ·.
	for _, want := range []string{"第 3 部短剧", "24 集 · @都市 · 简介一行"} {
		if !tt.HasText(want) {
			t.Fatalf("the list lost %q: %q", want, tt.Texts())
		}
	}
}
