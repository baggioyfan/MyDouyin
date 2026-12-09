package fq

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestProbeRawPlayinfo dumps the raw playinfo answer so the parse can be
// checked against what the server actually sends.
func TestProbeRawPlayinfo(t *testing.T) {
	if os.Getenv("FQ_PROBE") == "" {
		t.Skip("probe: set FQ_PROBE=1 to hit the network")
	}
	svc, err := NewService(Config{})
	if err != nil {
		t.Fatalf("new svc: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	bookID := "6488865791830658062"
	itemID := "6497487978556817934"

	res, err := svc.app.getOrigin(ctx, audioAPIHost, audioPlayInfoPath, [][2]string{
		{"book_id", bookID},
		{"item_ids", itemID},
		{"tone_id", "0"},
		{"req_type", "0"},
		{"is_local_book", "false"},
	})
	if err != nil {
		t.Fatalf("raw playinfo: %v", err)
	}
	s := string(res)
	if len(s) > 3000 {
		s = s[:3000]
	}
	fmt.Println("RAW:", s)

	// And the detail endpoint, for good measure.
	det, err := svc.app.getOrigin(ctx, audioAPIHost, audioDetailPath, [][2]string{
		{"version", "v3"},
		{"book_id", bookID},
	})
	if err != nil {
		fmt.Println("detail err:", err)
		return
	}
	d := string(det)
	if len(d) > 1500 {
		d = d[:1500]
	}
	fmt.Println("DETAIL RAW:", d)
}

// TestProbeShape2 digs into the 6.1.7 response shape: the video_model's
// video_list object, the row's is_encrypt/encryption_key, and which path
// yields a valid 16-byte key.
func TestProbeShape2(t *testing.T) {
	if os.Getenv("FQ_PROBE") == "" {
		t.Skip("probe: set FQ_PROBE=1 to hit the network")
	}
	svc, err := NewService(Config{})
	if err != nil {
		t.Fatalf("new svc: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	res, err := svc.app.getOrigin(ctx, audioAPIHost, audioPlayInfoPath, [][2]string{
		{"book_id", "6488865791830658062"},
		{"item_ids", "6497487978556817934"},
		{"tone_id", "0"},
		{"req_type", "0"},
		{"is_local_book", "false"},
	})
	if err != nil {
		t.Fatalf("raw playinfo: %v", err)
	}
	var rows []struct {
		ItemID        string `json:"item_id"`
		MainURL       string `json:"main_url"`
		IsEncrypt     bool   `json:"is_encrypt"`
		EncryptionKey string `json:"encryption_key"`
		VideoModel    string `json:"video_model"`
	}
	if err := json.Unmarshal(res, &rows); err != nil {
		t.Fatalf("rows: %v", err)
	}
	row := rows[0]
	fmt.Println("row-level: is_encrypt =", row.IsEncrypt, "key =", row.EncryptionKey)
	if k := deriveSpadeContentKey(row.EncryptionKey); k != "" {
		fmt.Println("spade-derive on row key:", k)
	} else {
		fmt.Println("spade-derive on row key: FAILED")
	}
	var model struct {
		Status    int             `json:"status"`
		Duration  float64         `json:"video_duration"`
		VideoList json.RawMessage `json:"video_list"`
	}
	if err := json.Unmarshal([]byte(row.VideoModel), &model); err != nil {
		t.Fatalf("model: %v", err)
	}
	fmt.Printf("model status=%d dur=%v video_list=%s\n", model.Status, model.Duration, string(model.VideoList)[:vmin(len(string(model.VideoList)), 900)])
	// The object form: video_1.
	var obj map[string]struct {
		MainURL   string          `json:"main_url"`
		BackupURL string          `json:"backup_url"`
		Encrypt   json.RawMessage `json:"encrypt_info"`
	}
	_ = json.Unmarshal(model.VideoList, &obj)
	for name, s := range obj {
		fmt.Println("stream:", name)
		fmt.Println("  enc:", string(s.Encrypt))
		if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s.MainURL)); err == nil && strings.HasPrefix(string(raw), "http") {
			fmt.Println("  main_url is b64 of an http url:", string(raw)[:vmin(60, len(raw))])
		} else if strings.HasPrefix(s.MainURL, "http") {
			fmt.Println("  main_url is plain:", s.MainURL[:vmin(60, len(s.MainURL))])
		} else {
			fmt.Println("  main_url unknown form:", s.MainURL[:vmin(50, len(s.MainURL))])
		}
		var info struct {
			Encrypt bool   `json:"encrypt"`
			Method  string `json:"encryption_method"`
			SpadeA  string `json:"spade_a"`
			KeyHex  string `json:"key_hex"`
		}
		_ = json.Unmarshal(s.Encrypt, &info)
		if info.SpadeA != "" {
			fmt.Println("  spade derive:", deriveSpadeContentKey(info.SpadeA))
		}
	}
}

func vmin(a, b int) int {
	if a < b {
		return a
	}
	return b
}
