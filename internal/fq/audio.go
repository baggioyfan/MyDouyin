package fq

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Chapter audio (听书). The fanqie app serves each chapter's narration as an
// HTTP audio file — human-read albums and the 智能朗读 synth alike. The
// playinfo endpoint answers a video_model JSON blob per chapter whose stream
// carries the CDN URL plus, for protected content, a CENC key envelope
// (spade_a) that the client expands into the 16-byte AES-CTR key itself.
//
// Everything here mirrors the reference client: the endpoints live on the
// sinfonlineb origin, the playinfo call honours the requested tone, and a
// stream whose encryption we cannot resolve is skipped rather than played.

// audioAPIHost is the origin the audio endpoints answer on. The text reader
// lives on sinfonlinea; audio wants the b pool, as the real app does.
const audioAPIHost = "https://api5-normal-sinfonlineb.fqnovel.com"

// AudioStream is one playable chapter audio: a CDN URL and, when the stream
// is CENC-protected, the 16-byte AES key to decrypt it with.
type AudioStream struct {
	ItemID string
	URL    string
	ToneID string

	// KeyHex is 32 lowercase hex chars for a cenc-aes-ctr stream, empty for
	// a plain one. Seconds is the model's video_duration in audio seconds.
	KeyHex  string
	Seconds float64
}

// Encrypted reports whether the stream needs CENC decryption before the
// bytes decodable.
func (a *AudioStream) Encrypted() bool { return a.KeyHex != "" }

// Key decodes KeyHex into the 16 AES bytes.
func (a *AudioStream) Key() ([]byte, error) {
	raw, err := hex.DecodeString(a.KeyHex)
	if err != nil {
		return nil, fmt.Errorf("fq: audio key hex: %w", err)
	}
	if len(raw) != 16 {
		return nil, fmt.Errorf("fq: audio key is %d bytes, want 16", len(raw))
	}
	return raw, nil
}

// ListenTone is one selectable narration voice: the id playinfo takes, plus
// the name and the one-line character note the app's own voice list carries.
type ListenTone struct {
	ID    string
	Label string
	Note  string
}

// DefaultListenTones is what a book without voice metadata offers.
func DefaultListenTones() []ListenTone {
	return []ListenTone{{ID: "0", Label: "默认音色"}}
}

// audioPlayInfoPath is the official single-chapter audio endpoint. Unlike the
// legacy video_model/mget bridge it honours the requested tone_id.
const audioPlayInfoPath = "/reading/reader/audio/playinfo/"

// audioDetailPath is the audio book's voice listing (a CSV of tone IDs).
const audioDetailPath = "/reading/bookapi/audio/detail/"

// audioToneInfoPath lists the book's 智能朗读 voices with their real names --
// 甜美少女音, 成熟大叔音 and the rest -- the list the official app shows.
const audioToneInfoPath = "/reading/bookapi/audio/toneinfo/"

// ListenAudioStream resolves the playable audio for one chapter. The answer is
// the first usable stream of the requested chapter row; unusable ones —
// foreign encryption schemes, undecryptable envelopes, dead rows — are
// skipped, and if none survive the error says no audio address came back.
func (s *Service) ListenAudioStream(ctx context.Context, sourceID, bookID, itemID, toneID string) (*AudioStream, error) {
	if err := ValidateStrictID(itemID); err != nil {
		return nil, err
	}
	if bookID != "" {
		if err := ValidateStrictID(bookID); err != nil {
			return nil, err
		}
	}
	tone := strings.TrimSpace(toneID)
	if tone == "" {
		tone = "0"
	}
	stream, err := s.audioPlayInfo(ctx, bookID, itemID, tone)
	// The server answers an empty body when it throttles the anonymous
	// device; a fresh registration is what the chapter reader does in the
	// same place, and it clears the audio endpoint too.
	if errors.Is(err, errEmptyResponse) || isAppDeviceRejected(err) {
		s.app.resetDevice()
		stream, err = s.audioPlayInfo(ctx, bookID, itemID, tone)
	}
	return stream, err
}

// audioPlayInfo is one unattempted ask: the playinfo rows of one chapter in
// one voice, parsed into a stream.
func (s *Service) audioPlayInfo(ctx context.Context, bookID, itemID, tone string) (*AudioStream, error) {
	data, err := s.app.getOrigin(ctx, audioAPIHost, audioPlayInfoPath, [][2]string{
		{"book_id", bookID},
		{"item_ids", itemID},
		{"tone_id", tone},
		{"req_type", "0"},
		{"is_local_book", "false"},
	})
	if err != nil {
		return nil, err
	}
	return parseAudioPlayInfo(data, itemID, tone)
}

// AudioTones lists the narration voices a book offers, from the audio
// detail endpoint. Voice metadata is decoration: any failure degrades to
// the default voice rather than an error.
func (s *Service) AudioTones(ctx context.Context, sourceID, bookID string) []ListenTone {
	tones := DefaultListenTones()
	if strings.TrimSpace(bookID) == "" {
		return tones
	}
	// The voice list with names is the one the listening page shows; the
	// bare CSV is the older answer and stays as the fallback.
	if data, err := s.app.getOrigin(ctx, audioAPIHost, audioToneInfoPath, [][2]string{
		{"book_id", bookID},
		{"is_exempt", "false"},
		{"is_local_book", "false"},
	}); err == nil {
		if named := parseAudioToneInfo(data); len(named) > 0 {
			return append(tones, named...)
		}
	}
	data, err := s.app.getOrigin(ctx, audioAPIHost, audioDetailPath, [][2]string{
		{"version", "v3"},
		{"book_id", bookID},
	})
	if err != nil {
		return tones
	}
	var payload struct {
		Tones string `json:"tones"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return tones
	}
	for _, id := range strings.Split(payload.Tones, ",") {
		id = strings.TrimSpace(id)
		if id == "" || id == "0" {
			continue
		}
		tones = append(tones, ListenTone{ID: id, Label: "音色 " + id})
	}
	return tones
}

// parseAudioToneInfo reads the toneinfo answer: the 智能朗读 voices in the
// order the server lists them, names and notes included. The synthetic
// default row is dropped -- a pure-TTS book answers NO_THIS_TONE for it.
func parseAudioToneInfo(data json.RawMessage) []ListenTone {
	var payload struct {
		Tones []struct {
			ID    json.RawMessage `json:"id"`
			Title string          `json:"title"`
			Desc  string          `json:"description"`
			Badge string          `json:"badge"`
		} `json:"tts_tones"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}
	out := make([]ListenTone, 0, len(payload.Tones))
	seen := map[string]bool{}
	for _, t := range payload.Tones {
		id := strings.TrimSpace(rawString(t.ID))
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(t.Title)
		if label == "" {
			label = "音色 " + id
		}
		out = append(out, ListenTone{ID: id, Label: label, Note: strings.TrimSpace(t.Desc)})
	}
	return out
}

// --- response shapes -------------------------------------------------------

// audioStreamRow is one entry of the playinfo data array. The row-level
// is_encrypt/encryption_key pair belongs to the older client shape (6.1.x):
// one spade envelope covers every stream of the model.
type audioStreamRow struct {
	ItemID        json.RawMessage `json:"item_id"`
	Code          json.RawMessage `json:"code"`
	Success       *bool           `json:"success"`
	Message       string          `json:"message"`
	MainURL       string          `json:"main_url"`
	BackupURL     string          `json:"backup_url"`
	Encrypt       json.RawMessage `json:"encrypt_info"`
	IsEncrypt     bool            `json:"is_encrypt"`
	EncryptionKey string          `json:"encryption_key"`
	VideoModel    string          `json:"video_model"`
	Duration      json.RawMessage `json:"video_duration"`
	Status        json.RawMessage `json:"status"`
	MediaType     string          `json:"media_type"`
}

// audioVideoStream is one stream of a video_model's video_list. The newer
// shape (7.2.x) sends a JSON array of these with a per-stream encrypt_info;
// the older one sends an object keyed "video_1"... with base64-wrapped URLs
// and no encrypt_info at all.
type audioVideoStream struct {
	MainURL    string          `json:"main_url"`
	BackupURL  string          `json:"backup_url"`
	BackupURL1 string          `json:"backup_url_1"`
	EncryptRaw json.RawMessage `json:"encrypt_info"`
}

// audioStreamList reads video_list in both of the server's shapes: the
// newer array and the older object (whose entries are taken in name order,
// so video_1 comes first as the reference client treats it).
type audioStreamList []audioVideoStream

func (l *audioStreamList) UnmarshalJSON(data []byte) error {
	var arr []audioVideoStream
	if err := json.Unmarshal(data, &arr); err == nil {
		*l = arr
		return nil
	}
	var obj map[string]audioVideoStream
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	names := make([]string, 0, len(obj))
	for name := range obj {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		*l = append(*l, obj[name])
	}
	return nil
}

// decodeAudioURL unwraps a stream's URL field: the plain http(s) text of the
// newer shape, or the base64 of such a text in the older one.
func decodeAudioURL(value string) string {
	s := strings.TrimSpace(value)
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	if raw, err := base64.StdEncoding.DecodeString(padBase64(s)); err == nil {
		u := strings.TrimSpace(string(raw))
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			return u
		}
	}
	return ""
}

type audioEncryptInfo struct {
	Encrypt *bool  `json:"encrypt"`
	Method  string `json:"encryption_method"`
	Kid     string `json:"kid"`
	SpadeA  string `json:"spade_a"`
	KeyHex  string `json:"key_hex"`
}

type audioVideoModel struct {
	Status    json.RawMessage `json:"status"`
	Message   string          `json:"message"`
	MediaType string          `json:"media_type"`
	Duration  json.RawMessage `json:"video_duration"`
	Streams   audioStreamList `json:"video_list"`
}

// parseAudioPlayInfo walks the playinfo rows the reference client does: skip
// rows for other chapters, fail on business errors, and pick the first
// stream whose key resolves.
func parseAudioPlayInfo(data json.RawMessage, itemID, tone string) (*AudioStream, error) {
	var rows []json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		// Some envelopes answer an object with the rows nested deeper.
		var wrapper struct {
			Rows []json.RawMessage `json:"data"`
		}
		if err2 := json.Unmarshal(data, &wrapper); err2 != nil || len(wrapper.Rows) == 0 {
			return nil, fmt.Errorf("fq: parse audio playinfo: %w", err)
		}
		rows = wrapper.Rows
	}
	var lastModelErr error
	for _, rawRow := range rows {
		var row audioStreamRow
		if err := json.Unmarshal(rawRow, &row); err != nil {
			continue
		}
		if id := rawString(row.ItemID); id != "" && id != itemID {
			continue
		}
		if code := rawInt64(row.Code); code != 0 && code != 200 {
			if row.Message != "" {
				return nil, fmt.Errorf("fq: audio playinfo: %s", row.Message)
			}
			continue
		}
		if row.Success != nil && !*row.Success {
			if row.Message != "" {
				return nil, fmt.Errorf("fq: audio playinfo: %s", row.Message)
			}
			continue
		}
		// The modern shape nests everything in the video_model JSON string;
		// the older one puts the URL and encryption on the row itself.
		if strings.TrimSpace(row.VideoModel) != "" {
			stream, err := parseAudioModelRow(&row, itemID, tone)
			if err != nil {
				lastModelErr = err
				continue
			}
			if stream != nil {
				return stream, nil
			}
			continue
		}
		key, err := resolveStreamKey(row.Encrypt)
		if err != nil {
			lastModelErr = err
			continue
		}
		url := strings.TrimSpace(row.MainURL)
		if url == "" {
			url = strings.TrimSpace(row.BackupURL)
		}
		if url == "" {
			continue
		}
		return &AudioStream{ItemID: itemID, URL: url, ToneID: tone, KeyHex: key}, nil
	}
	if lastModelErr != nil {
		return nil, lastModelErr
	}
	return nil, fmt.Errorf("fq: 未获取到音频地址")
}

// parseAudioModelRow reads one row's video_model: status, media type, and the
// first stream whose encryption resolves. A nil stream with a nil error means
// "nothing usable here, try the next row".
func parseAudioModelRow(row *audioStreamRow, itemID, tone string) (*AudioStream, error) {
	var model audioVideoModel
	if err := json.Unmarshal([]byte(row.VideoModel), &model); err != nil {
		return nil, nil // a malformed model is not a plain URL either: skip
	}
	if model.MediaType != "" && model.MediaType != "audio" {
		return nil, nil
	}
	if status := rawInt64(model.Status); status != 0 && status != 10 {
		if model.Message != "" {
			return nil, fmt.Errorf("fq: audio playinfo: %s", model.Message)
		}
		return nil, fmt.Errorf("fq: 音频资源暂不可用")
	}
	// Keep each URL with its own key; prefer the row's own URL when it
	// matches one of the model streams, exactly as the reference client.
	type candidate struct {
		url string
		key string
	}
	var candidates []candidate
	for _, stream := range model.Streams {
		key, err := resolveStreamKey(stream.EncryptRaw)
		if err != nil {
			return nil, err
		}
		for _, field := range []string{stream.MainURL, stream.BackupURL, stream.BackupURL1} {
			if url := decodeAudioURL(field); url != "" {
				candidates = append(candidates, candidate{url: url, key: key})
			}
		}
	}
	// The older client shape wraps one spade envelope over the whole row:
	// every stream plays under the key it expands to.
	if len(candidates) > 0 && row.IsEncrypt && strings.TrimSpace(row.EncryptionKey) != "" {
		key := deriveSpadeContentKey(row.EncryptionKey)
		if len(key) != 32 {
			return nil, fmt.Errorf("fq: audio CENC key did not resolve")
		}
		for i := range candidates {
			if candidates[i].key == "" {
				candidates[i].key = key
			}
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	for _, field := range []string{row.MainURL, row.BackupURL} {
		if url := decodeAudioURL(field); url != "" {
			for _, c := range candidates {
				if c.url == url {
					return &AudioStream{
						ItemID: itemID, URL: url, ToneID: tone,
						KeyHex: c.key, Seconds: rawFloat(model.Duration),
					}, nil
				}
			}
		}
	}
	first := candidates[0]
	return &AudioStream{
		ItemID: itemID, URL: first.url, ToneID: tone,
		KeyHex: first.key, Seconds: rawFloat(model.Duration),
	}, nil
}

// resolveStreamKey turns a stream's encrypt_info into the 32-hex CENC key:
// empty for a plain stream, the spade envelope expansion for cenc-aes-ctr,
// and an error for any other scheme (the stream must be skipped, not played
// garbled).
func resolveStreamKey(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" || trimmed == `""` || trimmed == "{}" {
		return "", nil
	}
	var info audioEncryptInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return "", fmt.Errorf("fq: audio encrypt_info: %w", err)
	}
	if info.Encrypt == nil || !*info.Encrypt {
		return "", nil
	}
	if info.Method != "" && info.Method != "cenc-aes-ctr" {
		return "", fmt.Errorf("fq: audio encryption %s is not supported", info.Method)
	}
	key := strings.ToLower(strings.TrimSpace(info.KeyHex))
	if key == "" {
		key = deriveSpadeContentKey(info.SpadeA)
	}
	if len(key) != 32 {
		return "", fmt.Errorf("fq: audio CENC key did not resolve")
	}
	return key, nil
}

// deriveSpadeContentKey expands the opaque spade_a envelope into the 16-byte
// CENC content key. The envelope is a short header followed by a byte stream
// scrambled with an alternating XOR/rotate walk; bytes 1..32 of the output
// are the key as hex text. Ported from the reference implementation, golden
// vectors in audio_test.go.
func deriveSpadeContentKey(value string) string {
	raw, err := base64.StdEncoding.DecodeString(padBase64(strings.TrimSpace(value)))
	if err != nil || len(raw) < 3 {
		return ""
	}
	outLen := len(raw) - int(raw[0]^raw[1]^raw[2]) + 0x2F
	if outLen < 33 || outLen+1 > len(raw) {
		return ""
	}
	buf := append([]byte(nil), raw[1:1+outLen]...)
	src := append([]byte(nil), buf...)
	var prevA, prevB byte = 0x55, 0xF6
	for i, cur := range src {
		keep := cur
		if i&1 == 0 {
			keep = prevA
			prevA = prevB
			prevB = cur
		}
		buf[i] = byte((int(prevA^cur) - popcount(i) - 0x15) & 0xFF)
		prevA = keep
	}
	keyHex := strings.TrimSpace(string(buf[1:33]))
	key, err := hex.DecodeString(keyHex)
	if err != nil || len(key) != 16 {
		return ""
	}
	return keyHex
}

func popcount(i int) int {
	n := 0
	for x := uint(i); x != 0; x &= x - 1 {
		n++
	}
	return n
}

func padBase64(s string) string {
	s = strings.NewReplacer("\r", "", "\n", "").Replace(s)
	if pad := (4 - len(s)%4) % 4; pad != 0 {
		s += strings.Repeat("=", pad)
	}
	return s
}

// --- tiny JSON helpers -----------------------------------------------------

// rawString reads a JSON value that may be a string or a number as text.
func rawString(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if len(trimmed) >= 2 && trimmed[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
		return ""
	}
	return trimmed
}

// rawInt64 reads a number (or numeric string) as int64, 0 when absent.
func rawInt64(raw json.RawMessage) int64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	var n int64
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	if s := rawString(raw); s != "" {
		var f float64
		if json.Unmarshal([]byte(s), &f) == nil {
			return int64(f)
		}
	}
	return 0
}

// rawFloat reads a number as float64, 0 when absent or not finite.
func rawFloat(raw json.RawMessage) float64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil && f > 0 && f < 1e15 {
		return f
	}
	return 0
}
