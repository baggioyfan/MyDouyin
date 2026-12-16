package fq_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"douyin/internal/fq"
)

func TestProbeAudioPlayinfo(t *testing.T) {
	if os.Getenv("FQ_PROBE") == "" {
		t.Skip("probe: set FQ_PROBE=1 to hit the network")
	}
	svc, serr := fq.NewService(fq.Config{})
	if serr != nil {
		t.Fatalf("new svc: %v", serr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	res, err := svc.Search(ctx, "斗破苍穹", 0, 5)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	for _, b := range res.Items {
		fmt.Println("book:", b.BookID, b.Title)
	}
	if len(res.Items) == 0 {
		t.Fatal("no books")
	}
	book := res.Items[0]
	dir, err := svc.Directory(ctx, book.SourceID, book.BookID, false)
	if err != nil {
		t.Fatalf("directory: %v", err)
	}
	items := dir.Chapters
	fmt.Println("chapters:", len(items))
	if len(items) == 0 {
		t.Fatal("no items")
	}
	fmt.Println("first:", items[0].ItemID, items[0].Title)
	tones := svc.AudioTones(ctx, book.SourceID, book.BookID)
	fmt.Println("tones:", len(tones))
	for _, tt := range tones {
		fmt.Println("  tone:", tt.ID, tt.Label)
	}
	tone := ""
	if len(tones) > 0 {
		tone = tones[0].ID
	}
	st, err := svc.ListenAudioStream(ctx, book.SourceID, book.BookID, items[0].ItemID, tone)
	if err != nil {
		t.Fatalf("playinfo: %v", err)
	}
	if st == nil {
		t.Fatal("playinfo nil stream")
	}
	u := st.URL
	if len(u) > 80 {
		u = u[:80]
	}
	fmt.Printf("stream url=%s enc=%v key=%v secs=%v\n", u, st.Encrypted(), st.KeyHex != "", st.Seconds)
}
