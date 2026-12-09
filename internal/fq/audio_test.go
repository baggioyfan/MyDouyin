package fq

import "testing"

// Golden vectors from the reference implementation's test suite: the spade_a
// envelope expands to exactly the key_hex the backend test asserted.
func TestDeriveSpadeContentKey(t *testing.T) {
	cases := []struct {
		spadeA string
		keyHex string
	}{
		{
			spadeA: "l7wZ+1azG8pUsS7NVIcYzWKCGvlWhCrVV5sa1lWsK+NnqC+2tg==",
			keyHex: "61826b7eceb342a9ad4fd9d7556be625",
		},
		{
			spadeA: "nbwTwF23F/5phBHDb4Qjz3KBC/lBtzrJcLI4y2qGEc9dhRWhoQ==",
			keyHex: "0f7a32fda0f04388ba27cf1d0a95b024",
		},
	}
	for _, tc := range cases {
		if got := deriveSpadeContentKey(tc.spadeA); got != tc.keyHex {
			t.Errorf("deriveSpadeContentKey(%q) = %q, want %q", tc.spadeA, got, tc.keyHex)
		}
	}
	if got := deriveSpadeContentKey(""); got != "" {
		t.Errorf("deriveSpadeContentKey(\"\") = %q, want empty", got)
	}
}

// The playinfo answer nests the streams in a video_model JSON string; the
// parser picks the requested chapter's row and keeps URL and key together.
func TestParseAudioPlayInfo(t *testing.T) {
	const itemID = "7181453438667096588"
	payload := []byte(`[
	 {"item_id":"7579131531361258521","video_model":"{\"status\":10,\"media_type\":\"audio\",\"video_list\":[{\"main_url\":\"https://cdn/other\",\"encrypt_info\":{\"encrypt\":true,\"kid\":\"aa\",\"spade_a\":\"l7wZ+1azG8pUsS7NVIcYzWKCGvlWhCrVV5sa1lWsK+NnqC+2tg==\",\"encryption_method\":\"cenc-aes-ctr\"}}]}"},
	 {"item_id":"` + itemID + `","video_duration":664.74,
	  "main_url":"https://cdn/x",
	  "video_model":"{\"status\":10,\"media_type\":\"audio\",\"video_duration\":664.74,\"video_list\":[{\"main_url\":\"https://cdn/x\",\"backup_url\":\"https://cdn/y\",\"encrypt_info\":{\"encrypt\":true,\"kid\":\"677752d8f8818bb4b2223c0e00f7a81a\",\"spade_a\":\"nbwTwF23F/5phBHDb4Qjz3KBC/lBtzrJcLI4y2qGEc9dhRWhoQ==\",\"encryption_method\":\"cenc-aes-ctr\"}}]}"}
	]`)
	stream, err := parseAudioPlayInfo(payload, itemID, "0")
	if err != nil {
		t.Fatalf("parseAudioPlayInfo: %v", err)
	}
	if stream.URL != "https://cdn/x" {
		t.Errorf("URL = %q, want the row's own main_url", stream.URL)
	}
	if stream.KeyHex != "0f7a32fda0f04388ba27cf1d0a95b024" {
		t.Errorf("KeyHex = %q", stream.KeyHex)
	}
	if !stream.Encrypted() {
		t.Error("Encrypted() = false for a cenc stream")
	}
	if seconds := stream.Seconds; seconds != 664.74 {
		t.Errorf("Seconds = %v", seconds)
	}
	key, err := stream.Key()
	if err != nil || len(key) != 16 {
		t.Fatalf("Key(): %v len=%d", err, len(key))
	}
}

// A plain stream (no encrypt flag) needs no key and plays as-is.
func TestParseAudioPlayInfoPlain(t *testing.T) {
	payload := []byte(`[{"item_id":"7181453438667096588","video_model":
	 "{\"status\":10,\"media_type\":\"audio\",\"video_list\":[{\"main_url\":\"https://cdn/plain\"}]}"}]`)
	stream, err := parseAudioPlayInfo(payload, "7181453438667096588", "0")
	if err != nil {
		t.Fatalf("parseAudioPlayInfo: %v", err)
	}
	if stream.Encrypted() || stream.KeyHex != "" {
		t.Errorf("plain stream reports encryption: %+v", stream)
	}
}

// A row-level business error wins over otherwise valid media rows.
func TestParseAudioPlayInfoBusinessError(t *testing.T) {
	payload := []byte(`[{"item_id":"7181453438667096588","code":7031,"message":"音频资源暂不可用"}]`)
	if _, err := parseAudioPlayInfo(payload, "7181453438667096588", "0"); err == nil {
		t.Fatal("want a business error, got none")
	}
}

// A foreign encryption scheme must be refused, not decoded garbled.
func TestParseAudioPlayInfoForeignScheme(t *testing.T) {
	payload := []byte(`[{"item_id":"7181453438667096588","video_model":
	 "{\"status\":10,\"media_type\":\"audio\",\"video_list\":[{\"main_url\":\"https://cdn/x\",\"encrypt_info\":{\"encrypt\":true,\"encryption_method\":\"cbcs\",\"kid\":\"k\"}}]}"}]`)
	if _, err := parseAudioPlayInfo(payload, "7181453438667096588", "0"); err == nil {
		t.Fatal("want an unsupported-scheme error, got none")
	}
}
