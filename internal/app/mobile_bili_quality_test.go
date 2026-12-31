package app

import (
	"reflect"
	"testing"

	"douyin/internal/bili"
)

// A B站 video's 清晰度 menu offers what a phone can play as it is: options
// that ask for a login or 大会员 are left out, the playing definition stays
// even when playurl did not list it, and every label maps back to a qn.
func TestMobileBiliQualityMenu(t *testing.T) {
	pb := bili.Playback{
		Quality:      64,
		QualityLabel: "高清 720P",
		AcceptQualities: []bili.QualityOption{
			{QN: 80, Label: "高清 1080P", NeedLogin: true},
			{QN: 64, Label: "高清 720P"},
			{QN: 32, Label: "标清 480P"},
			{QN: 16, Label: "流畅 360P"},
			{QN: 112, Label: "1080P+", NeedVIP: true},
		},
	}
	labels, cur, qnOf := mobileBiliQualityMenu(pb)
	if want := []string{"高清 720P", "标清 480P", "流畅 360P"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	if cur != "高清 720P" || qnOf["标清 480P"] != 32 || qnOf["流畅 360P"] != 16 {
		t.Fatalf("cur = %q, qnOf = %v", cur, qnOf)
	}
	if _, ok := qnOf["高清 1080P"]; ok {
		t.Fatalf("locked definition made it into the menu: %v", qnOf)
	}

	// Playing a definition playurl left out of accept_quality (a try_look
	// stream, say): it still leads the menu and maps to what is playing.
	tried := bili.Playback{
		Quality:      80,
		QualityLabel: "高清 1080P",
		AcceptQualities: []bili.QualityOption{
			{QN: 64, Label: "高清 720P"},
			{QN: 32, Label: "标清 480P"},
		},
	}
	labels, cur, qnOf = mobileBiliQualityMenu(tried)
	if want := []string{"高清 1080P", "高清 720P", "标清 480P"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("tried labels = %v, want %v", labels, want)
	}
	if cur != "高清 1080P" || qnOf["高清 1080P"] != 80 || qnOf["高清 720P"] != 64 {
		t.Fatalf("tried cur = %q, qnOf = %v", cur, qnOf)
	}

	// playurl's short name for the playing definition ("1080P") must not sit
	// next to the menu's own name for the same qn ("高清 1080P").
	short := bili.Playback{
		Quality:      80,
		QualityLabel: "1080P",
		AcceptQualities: []bili.QualityOption{
			{QN: 80, Label: "高清 1080P"},
			{QN: 64, Label: "高清 720P"},
			{QN: 16, Label: "流畅 360P"},
		},
	}
	labels, cur, qnOf = mobileBiliQualityMenu(short)
	if want := []string{"高清 1080P", "高清 720P", "流畅 360P"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("short labels = %v, want %v", labels, want)
	}
	if cur != "高清 1080P" || qnOf["高清 1080P"] != 80 {
		t.Fatalf("short cur = %q, qnOf = %v", cur, qnOf)
	}
}

// A live room's menu keeps playurl's own order and names, and maps each back
// to its qn.
func TestMobileBiliLiveQualityMenu(t *testing.T) {
	pb := bili.LivePlayback{
		Quality:      400,
		QualityLabel: "蓝光",
		AcceptQualities: []bili.LiveQuality{
			{QN: 10000, Label: "原画"},
			{QN: 400, Label: "蓝光"},
			{QN: 250, Label: "超清"},
			{QN: 150, Label: "高清"},
		},
	}
	labels, cur, qnOf := mobileBiliLiveQualityMenu(pb, 0)
	if want := []string{"原画", "蓝光", "超清", "高清"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	if cur != "蓝光" || qnOf["原画"] != 10000 || qnOf["高清"] != 150 {
		t.Fatalf("cur = %q, qnOf = %v", cur, qnOf)
	}

	// accept_qn lists the room's tiers, not what the account is given: an
	// account that is not signed in is handed 超清 however high it asks, so
	// the menu stops at what playurl actually returned for the top tier.
	anon := bili.LivePlayback{
		Quality:      250,
		QualityLabel: "超清",
		AcceptQualities: []bili.LiveQuality{
			{QN: 20000, Label: "4K"},
			{QN: 10000, Label: "原画"},
			{QN: 400, Label: "蓝光"},
			{QN: 250, Label: "超清"},
		},
	}
	if top := mobileBiliLiveTopQN(anon); top != 20000 {
		t.Fatalf("top = %d, want 20000", top)
	}
	labels, cur, qnOf = mobileBiliLiveQualityMenu(anon, 250)
	if want := []string{"超清"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("anon labels = %v, want %v", labels, want)
	}
	if cur != "超清" || qnOf["超清"] != 250 || len(qnOf) != 1 {
		t.Fatalf("anon cur = %q, qnOf = %v", cur, qnOf)
	}
	// 大会员 ceiling: 原画 reachable, 4K not.
	labels, cur, _ = mobileBiliLiveQualityMenu(anon, 10000)
	if want := []string{"原画", "蓝光", "超清"}; !reflect.DeepEqual(labels, want) {
		t.Fatalf("no-vip labels = %v, want %v", labels, want)
	}
}
