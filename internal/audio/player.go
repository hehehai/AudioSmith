package audio

import (
	"os"
	"sync/atomic"
	"time"

	myaudio "github.com/egoist/mygo/audio"
)

// Player plays one take at a time, identified by an id, streaming it from
// its file (myaudio.OpenStream decodes about a second ahead), so long
// audio plays without being read into memory. Loading opens the file and
// reads its header only. Use it from the UI thread (not goroutine-safe).
type Player struct {
	id       string
	p        *myaudio.Player
	stream   *Stream       // the audio of a take still rendering (PlayStream); nil for files
	reader   *StreamReader // the player's reader of stream
	preview  bool          // true for PlayPreview (cleared on natural end)
	gen      uint64        // incremented on every load/PlayStream/PlayPreview/Stop
	endedGen atomic.Uint64 // set to gen by myaudio.Player.OnEnd goroutine
	onEnd    func()        // called from a background goroutine when playback reaches EOF
	offEnd   func()        // unregisters the current player's OnEnd listener
}

// SetOnEnd registers fn to be called (from a background goroutine) when
// playback reaches its natural end. Call FinishEnded on the UI thread to
// reset ended state and refresh views.
func (pl *Player) SetOnEnd(fn func()) {
	pl.onEnd = fn
}

func (pl *Player) attachEnd(p *myaudio.Player) {
	if p == nil {
		return
	}
	pl.gen++
	gen := pl.gen
	fn := pl.onEnd
	pl.endedGen.Store(0)
	pl.offEnd = p.OnEnd(func() {
		pl.endedGen.Store(gen)
		if fn != nil {
			fn()
		}
	})
}

func (pl *Player) atEnd() bool {
	if pl.p == nil || pl.p.Playing() {
		return false
	}
	if pl.gen != 0 && pl.endedGen.Load() == pl.gen {
		return true
	}
	if d := pl.Duration(); d > 0 && pl.p.Position() >= d-20*time.Millisecond {
		return true
	}
	return false
}

// FinishEnded resets the player if it has naturally reached EOF. Call on
// the UI thread when notified by OnEnd. Returns true if state was reset.
func (pl *Player) FinishEnded() bool {
	if !pl.atEnd() {
		return false
	}
	pl.endedGen.Store(0)
	if pl.preview || (pl.stream != nil && pl.stream.Done()) {
		pl.Stop()
		return true
	}
	pl.p.Seek(0)
	return true
}

func (pl *Player) load(id, path string) error {
	pl.Stop()
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	p, err := myaudio.OpenStream(f) // closes f when the player closes
	if err != nil {
		f.Close()
		return err
	}
	pl.id = id
	pl.p = p
	pl.preview = false
	pl.attachEnd(p)
	return nil
}

// Toggle plays id's audio at path, loading it first, or pauses it while it
// plays. A preview stream or preview clip of id that ended gives way to the
// file, and a file paused or ended at EOF rewinds to the start before playing.
func (pl *Player) Toggle(id, path string) error {
	if pl.id == id && pl.p != nil && !pl.p.Playing() && (pl.preview || (pl.stream != nil && pl.stream.Done())) {
		pl.Stop()
	}
	if pl.id != id || pl.p == nil {
		if err := pl.load(id, path); err != nil {
			return err
		}
	}
	if pl.p.Playing() {
		pl.p.Pause()
	} else {
		if pl.atEnd() {
			pl.endedGen.Store(0)
			pl.p.Seek(0)
		}
		pl.p.Play()
	}
	return nil
}

// Play ensures id's audio at path is playing, loading it if needed and
// rewinding to the start if it had reached the end.
func (pl *Player) Play(id, path string) error {
	if pl.id == id && pl.p != nil && !pl.p.Playing() && (pl.preview || (pl.stream != nil && pl.stream.Done())) {
		pl.Stop()
	}
	if pl.id != id || pl.p == nil {
		if err := pl.load(id, path); err != nil {
			return err
		}
	}
	if pl.p.Playing() {
		return nil
	}
	if pl.atEnd() {
		pl.endedGen.Store(0)
		pl.p.Seek(0)
	}
	pl.p.Play()
	return nil
}

// PlayStream plays s, audio that grows while it plays, as id's: the
// preview of a take still rendering. Stop (or another Toggle or
// PlayStream) closes it.
func (pl *Player) PlayStream(id string, s *Stream) {
	pl.Stop()
	pl.id, pl.stream, pl.reader, pl.preview = id, s, s.NewReader(), false
	pl.p = myaudio.NewPlayer(pl.reader)
	pl.attachEnd(pl.p)
	pl.p.Play()
}

// Streaming reports whether id's audio is a preview stream.
func (pl *Player) Streaming(id string) bool { return pl.p != nil && pl.id == id && pl.stream != nil }

// Stop stops, closes the stream (and its file) and forgets the audio.
func (pl *Player) Stop() {
	pl.gen++
	pl.endedGen.Store(0)
	if pl.offEnd != nil {
		pl.offEnd()
		pl.offEnd = nil
	}
	if pl.reader != nil {
		pl.reader.Close() // wakes the player's decoder if it waits for audio
	}
	if pl.p != nil {
		pl.p.Close()
	}
	pl.p, pl.stream, pl.reader, pl.preview = nil, nil, nil, false
	pl.id = ""
}

// Current is the id of the loaded audio, playing or paused; "" when none.
func (pl *Player) Current() string { return pl.id }

// Active reports whether anything is playing.
func (pl *Player) Active() bool { return pl.p != nil && pl.p.Playing() }

// Playing reports whether id is playing.
func (pl *Player) Playing(id string) bool {
	return pl.p != nil && pl.id == id && pl.p.Playing()
}

// Left is when to look whether the audio playing ended: soon after the
// time it has left, within leftMax, or leftStream for a stream still
// growing; 0 when nothing plays.
func (pl *Player) Left() time.Duration {
	if !pl.Active() {
		return 0
	}
	d := pl.p.Duration()
	if pl.stream != nil || d <= 0 {
		return leftStream
	}
	return min(max(d-pl.p.Position()+leftEnd, leftEnd), leftMax)
}

// Left's bounds: a margin past the end, the longest wait, a stream's.
const (
	leftEnd    = 50 * time.Millisecond
	leftMax    = 2 * time.Second
	leftStream = 200 * time.Millisecond
)

// Duration returns the total duration of the loaded audio (or stream
// duration while streaming), or 0 when nothing is loaded.
func (pl *Player) Duration() time.Duration {
	if pl.p == nil {
		return 0
	}
	if pl.stream != nil {
		return time.Duration(pl.stream.Seconds() * float64(time.Second))
	}
	return pl.p.Duration()
}

// Position returns the current playback position, or 0 when nothing is loaded.
func (pl *Player) Position() time.Duration {
	if pl.p == nil {
		return 0
	}
	return pl.p.Position()
}

// ToggleCurrent toggles play/pause on the currently loaded audio. If it is
// paused at the end of the clip, it rewinds to the start before playing.
// Returns false if no audio is loaded.
func (pl *Player) ToggleCurrent() bool {
	if pl.p == nil {
		return false
	}
	if pl.p.Playing() {
		pl.p.Pause()
		return true
	}
	if pl.atEnd() {
		pl.endedGen.Store(0)
		pl.p.Seek(0)
	}
	pl.p.Play()
	return true
}

// SeekTo moves the currently loaded audio to pos, clamped to [0, duration].
// Returns false if nothing is loaded or duration is unknown.
func (pl *Player) SeekTo(pos time.Duration) bool {
	if pl.p == nil {
		return false
	}
	d := pl.Duration()
	if d <= 0 {
		return false
	}
	if pos < 0 {
		pos = 0
	} else if pos > d {
		pos = d
	}
	pl.endedGen.Store(0)
	pl.p.Seek(pos)
	return true
}

// SeekBy moves the currently loaded audio by delta relative to its current
// position, clamped to [0, duration]. Returns false if nothing is loaded.
func (pl *Player) SeekBy(delta time.Duration) bool {
	if pl.p == nil {
		return false
	}
	return pl.SeekTo(pl.p.Position() + delta)
}

// Progress is where id is, from 0 to 1 (0 when it is not loaded).
func (pl *Player) Progress(id string) float32 {
	if pl.p == nil || pl.id != id {
		return 0
	}
	d := pl.p.Duration()
	if pl.stream != nil {
		d = time.Duration(pl.stream.Seconds() * float64(time.Second))
	}
	if d <= 0 {
		return 0
	}
	return min(float32(pl.p.Position())/float32(d), 1)
}

// Seek moves id to fraction (0–1) of its length, if it is loaded.
func (pl *Player) Seek(id string, fraction float32) {
	if pl.p == nil || pl.id != id {
		return
	}
	d := pl.p.Duration()
	if pl.stream != nil {
		d = time.Duration(pl.stream.Seconds() * float64(time.Second))
	}
	pl.endedGen.Store(0)
	pl.p.Seek(time.Duration(float64(d) * float64(fraction)))
}
