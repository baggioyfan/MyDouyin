//go:build !android

package media

import "context"

// OpenAudioCENC off the phone falls back to the plain stream. The phone is
// where fq 听书 lives, and the stub platforms have no audio to decrypt for;
// the real decryption lives in cenc_audio.go's android build, which layers a
// cencPlan over the HTTP source before the decoder reads it.
func OpenAudioCENC(ctx context.Context, source string, opts StreamOptions, key []byte) (*Music, error) {
	return OpenAudio(ctx, source, opts)
}
