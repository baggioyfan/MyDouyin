package media

import (
	"errors"

	"github.com/pion/opus"

	"github.com/egoist/mygo/audio/mp4"
)

// 番茄's 智能朗读 hands its chapters back as an Opus track in an MP4 container
// (sample entry "Opus", codec private "dOps"). mygo decodes MP4 with a codec
// registry that ships AAC, ALAC, FLAC and Opus-less others, so the phone's
// reader had no way to turn those packets into sound: "mp4: no codec
// registered for Opus". This registers one, and the rest of the app's audio
// pipeline -- range reads, CENC decryption, AudioTrack output, rate and seek --
// then plays them like any other stream.

func init() {
	mp4.RegisterCodec("Opus", func(config []byte) (mp4.Codec, error) {
		return newOpusMP4Codec(config)
	})
}

// opusMP4Rate is the rate Opus decodes at; every packet is 48 kHz internally.
const opusMP4Rate = 48000

// opusMP4MaxFrames is the longest a packet may decode to: 120 ms.
const opusMP4MaxFrames = opusMP4Rate * 120 / 1000

// opusMP4Codec decodes one track's Opus packets to interleaved stereo floats,
// the shape mygo's MP4 decoder and mixer want.
type opusMP4Codec struct {
	dec      opus.Decoder
	channels int
	pcm      []int16
}

// opusMP4Channels reads the output channel count out of the dOps box: byte 0
// is the box version, byte 1 the channel count. A missing box means mono, the
// shape these chapters are read in.
func opusMP4Channels(config []byte) int {
	for i := 0; i+6 <= len(config); i++ {
		if string(config[i:i+4]) != "dOps" {
			continue
		}
		body := config[i+4:]
		if len(body) < 2 {
			return 1
		}
		if n := int(body[1]); n == 1 || n == 2 {
			return n
		}
		return 1
	}
	return 1
}

func newOpusMP4Codec(config []byte) (*opusMP4Codec, error) {
	channels := opusMP4Channels(config)
	dec, err := opus.NewDecoderWithOutput(opusMP4Rate, channels)
	if err != nil {
		return nil, err
	}
	return &opusMP4Codec{dec: dec, channels: channels}, nil
}

func (c *opusMP4Codec) SampleRate() int { return opusMP4Rate }

// Reset forgets the packets decoded before, as after a seek: the decoder
// keeps state across packets, so a fresh one starts clean.
func (c *opusMP4Codec) Reset() {
	if dec, err := opus.NewDecoderWithOutput(opusMP4Rate, c.channels); err == nil {
		c.dec = dec
	}
}

// Preroll and PacketFrames are 0: Opus packets stand alone, and their length
// varies with what the encoder chose.
func (c *opusMP4Codec) Preroll() int      { return 0 }
func (c *opusMP4Codec) PacketFrames() int { return 0 }

// Decode appends one packet's sound to dst as interleaved left/right floats.
// A mono track plays in both channels, as the decoder's own contract asks.
func (c *opusMP4Codec) Decode(dst []float32, packet []byte) ([]float32, error) {
	if len(packet) == 0 {
		return dst, nil
	}
	want := opusMP4MaxFrames * c.channels
	if cap(c.pcm) < want {
		c.pcm = make([]int16, want)
	}
	pcm := c.pcm[:want]
	frames, err := c.dec.DecodeToInt16(packet, pcm)
	if err != nil {
		return dst, err
	}
	if frames < 0 || frames*c.channels > len(pcm) {
		return dst, errors.New("media: opus decoded past its buffer")
	}
	if c.channels == 1 {
		for i := 0; i < frames; i++ {
			v := float32(pcm[i]) / 32768
			dst = append(dst, v, v)
		}
		return dst, nil
	}
	for i := 0; i < frames*2; i++ {
		dst = append(dst, float32(pcm[i])/32768)
	}
	return dst, nil
}
