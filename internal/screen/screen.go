// Package screen is the phone's own screen brightness and media volume, the
// two values a player's side gestures move: the left of the video drags the
// brightness, the right the volume, as a phone's own player has it.
//
// Brightness rides the window it was asked on, so a player that raised it
// hands the system's own back when it leaves (Restore). The calls are a
// plugin's native code, which only a phone answers: elsewhere every one
// reports errors.ErrUnsupported.
package screen

import (
	"context"

	"github.com/egoist/mygo"
)

// Bright is the screen's brightness as the phone holds it: 0..1, and System
// says the value read is the system's own setting rather than one a player
// has overridden.
type Bright struct {
	Value  float64 `json:"value"`
	System bool    `json:"system"`
}

// Vol is the media volume: where it sits and how far it goes.
type Vol struct {
	Value int `json:"value"`
	Max   int `json:"max"`
}

// Brightness reads the screen's brightness.
func Brightness(ctx context.Context) (Bright, error) {
	var b Bright
	err := mygo.Native("screen").Call(ctx, "brightness", nil, &b)
	return b, err
}

// SetBrightness puts the screen's brightness at v, 0..1.
func SetBrightness(ctx context.Context, v float64) error {
	return mygo.Native("screen").Call(ctx, "brightness", map[string]float64{"value": v}, nil)
}

// Restore gives the system's own brightness back, which a player owes the
// screen when it leaves.
func Restore(ctx context.Context) error {
	return mygo.Native("screen").Call(ctx, "restoreBrightness", nil, nil)
}

// Volume reads the media volume and its range.
func Volume(ctx context.Context) (Vol, error) {
	var v Vol
	err := mygo.Native("screen").Call(ctx, "volume", nil, &v)
	return v, err
}

// SetVolume puts the media volume at v, within the range Volume read.
func SetVolume(ctx context.Context, v int) error {
	return mygo.Native("screen").Call(ctx, "volume", map[string]int{"value": v}, nil)
}
