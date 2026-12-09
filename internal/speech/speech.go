// Package speech is a native module: its interfaces are implemented in
// Swift, Kotlin, Rust or Zig, in the directory of the language (see AGENTS.md).
//
// Speaker turns text into speech with the phone's own reader (Android's
// TextToSpeech): the 智能朗读 of a book whose chapters have no human-narrated
// audio, at a pace the listener picks.
package speech

// Speaker reads text aloud with the system's speech engine. On the phones
// that have one this is TextToSpeech; a desktop or a phone without a voice
// answers ErrUnsupported from the constructor.
//
//mygo:native
type Speaker interface {
	// Speak reads text aloud at rate (1.0 the voice's own pace, up to 4.0),
	// stopping any speech in progress first. done runs once all of text
	// finished reading (failed false), or once the reading stopped short
	// (failed true, message says why).
	Speak(text string, rate float64, done func(failed bool, message string)) error
	// Stop silences the speech in progress; the done of that speech does
	// not run.
	Stop() error
}
