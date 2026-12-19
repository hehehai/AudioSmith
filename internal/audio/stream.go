package audio

import (
	"encoding/binary"
	"io"
	"sync"
)

// Stream is audio that grows while it plays: the Studio's preview of a
// take still rendering. The render's chunks are appended as they arrive
// (Append, AppendPCM16) and Finish marks the end. Readers (NewReader) are
// mygo/audio Decoders over it, each with its own position: Read waits for
// audio that has not arrived yet (the player plays silence meanwhile) and
// ends after Finish. Samples are kept as 16-bit, up to a cap; audio past
// the cap is dropped (the take's file has it all).
//
// Every method may be called from any goroutine.
type Stream struct {
	mu       sync.Mutex
	cond     sync.Cond
	rate     int
	channels int
	blocks   [][]int16
	n        int // sample count, even after Close releases storage
	max      int // samples kept at most
	done     bool
	closed   bool
}

// NewStream returns an empty stream of rate/channels audio keeping at
// most maxSeconds of it (0: 30 minutes).
func NewStream(rate, channels int, maxSeconds float64) *Stream {
	if channels < 1 {
		channels = 1
	}
	if maxSeconds <= 0 {
		maxSeconds = 30 * 60
	}
	s := &Stream{rate: rate, channels: channels, max: int(maxSeconds*float64(rate)) * channels}
	s.cond.L = &s.mu
	return s
}

// Use fixed-size blocks so extending a long preview never copies all prior
// samples under the playback lock. Blocks need not end on frame boundaries.
const streamBlock = 16384

// write appends whole frames and wakes readers once per protocol chunk.
func (s *Stream) write(n int, fill func([]int16, int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n = min(n, s.max-s.n)
	n -= n % s.channels
	if s.done || s.closed || n <= 0 {
		return
	}
	for off := 0; off < n; {
		if s.n%streamBlock == 0 {
			s.blocks = append(s.blocks, make([]int16, min(streamBlock, s.max-s.n)))
		}
		block := s.blocks[s.n/streamBlock][s.n%streamBlock:]
		k := min(len(block), n-off)
		fill(block[:k], off)
		off += k
		s.n += k
	}
	s.cond.Broadcast()
}

// Append adds interleaved float samples (whole frames).
func (s *Stream) Append(samples []float32) {
	s.write(len(samples), func(dst []int16, off int) {
		for i, v := range samples[off : off+len(dst)] {
			dst[i] = int16(min(max(v, -1), 1) * 32767)
		}
	})
}

// AppendPCM16 adds little-endian 16-bit PCM (the protocol's "pcm16le").
func (s *Stream) AppendPCM16(data []byte) {
	s.write(len(data)/2, func(dst []int16, off int) {
		pcm := data[2*off:]
		for i := range dst {
			dst[i] = int16(binary.LittleEndian.Uint16(pcm[2*i:]))
		}
	})
}

// Finish marks the end: readers return io.EOF once they read everything.
func (s *Stream) Finish() {
	s.mu.Lock()
	s.done = true
	s.cond.Broadcast()
	s.mu.Unlock()
}

// Done reports whether Finish was called.
func (s *Stream) Done() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

// Seconds is how much audio the stream has.
func (s *Stream) Seconds() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rate == 0 {
		return 0
	}
	return float64(s.n/s.channels) / float64(s.rate)
}

// Close ends the stream for good (an abandoned render), waking readers and
// releasing sample storage while keeping duration metadata.
func (s *Stream) Close() error {
	s.mu.Lock()
	s.closed = true
	s.blocks = nil
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}

// NewReader returns a decoder of the stream from its start.
func (s *Stream) NewReader() *StreamReader { return &StreamReader{s: s} }

// StreamReader reads a Stream: a mygo/audio Decoder. Closing it (the
// player does when it closes) wakes a Read that waits, and leaves the
// stream to other readers.
type StreamReader struct {
	s      *Stream
	pos    int // next sample (guarded by s.mu)
	closed bool
}

// SampleRate implements mygo/audio.Decoder.
func (r *StreamReader) SampleRate() int { return r.s.rate }

// Channels implements mygo/audio.Decoder.
func (r *StreamReader) Channels() int { return r.s.channels }

// Read implements mygo/audio.Decoder: it waits until there is audio to
// read, the stream is finished, or either is closed.
func (r *StreamReader) Read(buf []float32) (int, error) {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	for r.pos >= s.n && !s.done && !s.closed && !r.closed {
		s.cond.Wait()
	}
	if r.closed || s.closed || r.pos >= s.n {
		return 0, io.EOF
	}
	n := min(len(buf), s.n-r.pos)
	n -= n % s.channels
	for off := 0; off < n; {
		block := s.blocks[r.pos/streamBlock][r.pos%streamBlock:]
		k := min(len(block), n-off)
		for i, v := range block[:k] {
			buf[off+i] = float32(v) / 32768
		}
		off += k
		r.pos += k
	}
	return n, nil
}

// SetPosition implements mygo/audio.Decoder; a frame past the audio that
// arrived so far moves to its end.
func (r *StreamReader) SetPosition(frame int64) error {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	r.pos = int(min(max(frame, 0), int64(s.n/s.channels))) * s.channels
	return nil
}

// Len implements mygo/audio.Decoder: unknown (-1) until the stream is
// finished.
func (r *StreamReader) Len() int64 {
	s := r.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done {
		return -1
	}
	return int64(s.n / s.channels)
}

// Close implements io.Closer.
func (r *StreamReader) Close() error {
	s := r.s
	s.mu.Lock()
	r.closed = true
	s.cond.Broadcast()
	s.mu.Unlock()
	return nil
}
