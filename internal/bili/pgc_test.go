package bili

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A season's episodes list can carry a trailer next to the episode it trails,
// both under the same number. 守护解放西3 comes back from the live API as 19
// entries for 10 episodes; the phone drew all 19 as buttons and offered 2..10
// twice, the first pass being trailers. This is that payload, trimmed.
const pgcWithTrailers = `{"code":0,"result":{
  "season_id":40509,"media_id":1,"title":"守护解放西3",
  "new_ep":{"desc":"全10集"},
  "episodes":[
    {"id":451889,"cid":1001,"title":"1","long_title":"解放西新番","badge":"限免"},
    {"id":457798,"cid":1002,"title":"2","long_title":"危险关系","badge":"预告"},
    {"id":465921,"cid":1003,"title":"3","long_title":"治青春","badge":"预告"},
    {"id":451890,"cid":2002,"title":"2","long_title":"危险关系","badge":"会员"},
    {"id":451891,"cid":2003,"title":"3","long_title":"治青春","badge":"会员"},
    {"id":451892,"cid":2004,"title":"4","long_title":"意外之外","badge":"会员"}
  ]}}`

func TestPGCSeasonDetailKeepsOneEntryPerEpisode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, pgcWithTrailers)
	}))
	defer srv.Close()

	c := New(Config{BaseURL: srv.URL})
	d, err := c.PGCSeasonDetail(context.Background(), 40509, 0)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if got, want := len(d.Episodes), 4; got != want {
		t.Fatalf("episodes = %d, want %d (%v)", got, want, titles(d.Episodes))
	}
	want := []struct {
		title string
		epid  int64
		badge string
	}{
		{"1", 451889, "限免"},
		{"2", 451890, "会员"}, // the trailer's slot is taken by the episode
		{"3", 451891, "会员"},
		{"4", 451892, "会员"},
	}
	for i, w := range want {
		ep := d.Episodes[i]
		if ep.Title != w.title || ep.EPID != w.epid || ep.Badge != w.badge {
			t.Errorf("episodes[%d] = {%q epid=%d badge=%q}, want {%q epid=%d badge=%q}",
				i, ep.Title, ep.EPID, ep.Badge, w.title, w.epid, w.badge)
		}
	}
}

// A season that is nothing but promos keeps every entry: they are the only
// things there are to watch, and their titles differ anyway.
func TestPGCSeasonDetailKeepsPromoOnlySeason(t *testing.T) {
	const body = `{"code":0,"result":{"season_id":1,"title":"间谍过家家 第三季",
	  "episodes":[
	    {"id":1,"cid":11,"title":"正式PV","badge":"预告"},
	    {"id":2,"cid":12,"title":"角色PV：劳埃德","badge":"预告"},
	    {"id":3,"cid":13,"title":"先导PV","badge":"预告"}]}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	d, err := New(Config{BaseURL: srv.URL}).PGCSeasonDetail(context.Background(), 1, 0)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(d.Episodes) != 3 {
		t.Fatalf("episodes = %d, want 3 (%v)", len(d.Episodes), titles(d.Episodes))
	}
}

func titles(eps []PGCEpisode) []string {
	out := make([]string, len(eps))
	for i, ep := range eps {
		out[i] = ep.Title
	}
	return out
}
