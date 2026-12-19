package audio

import (
	"encoding/binary"
	"io"
	"testing"
	"time"
)

func TestStreamReadsWhatArrives(t *testing.T) {
	s := NewStream(1000, 1, 0)
	r := s.NewReader()
	got := make(chan []float32)
	go func() {
		var all []float32
		buf := make([]float32, 64)
		for {
			n, err := r.Read(buf)
			all = append(all, buf[:n]...)
			if err == io.EOF {
				break
			}
		}
		got <- all
	}()
	s.Append([]float32{0.5, -0.5, 2}) // clipped
	pcm := make([]byte, 4)
	binary.LittleEndian.PutUint16(pcm, uint16(int16(16384)))
	binary.LittleEndian.PutUint16(pcm[2:], uint16(0x8000))
	time.Sleep(10 * time.Millisecond) // the reader waits meanwhile
	s.AppendPCM16(pcm)
	if r.Len() != -1 {
		t.Error("length known before Finish")
	}
	s.Finish()
	all := <-got
	want := []float32{16383.5 / 32768, -16383.5 / 32768, 32767.0 / 32768, 0.5, -1}
	if len(all) != len(want) {
		t.Fatalf("read %v", all)
	}
	for i := range want {
		if d := all[i] - want[i]; d > 1e-4 || d < -1e-4 {
			t.Errorf("sample %d: %v want %v", i, all[i], want[i])
		}
	}
	if r.Len() != 5 || !s.Done() || s.Seconds() != 0.005 {
		t.Errorf("len %d done %v seconds %v", r.Len(), s.Done(), s.Seconds())
	}
	// Seeking back replays; past the end stops at the end.
	r.SetPosition(3)
	buf := make([]float32, 8)
	if n, _ := r.Read(buf); n != 2 {
		t.Errorf("after seek read %d", n)
	}
	r.SetPosition(99)
	if _, err := r.Read(buf); err != io.EOF {
		t.Errorf("past the end: %v", err)
	}
	// A second reader starts at the start; closing one leaves the other.
	r2 := s.NewReader()
	r.Close()
	if n, _ := r2.Read(buf); n != 5 {
		t.Errorf("second reader read %d", n)
	}
	// Appending after Finish is ignored.
	s.Append([]float32{1})
	if r2.Len() != 5 {
		t.Error("appended after Finish")
	}
}

func TestStreamCloseWakesReader(t *testing.T) {
	s := NewStream(1000, 2, 0)
	r := s.NewReader()
	done := make(chan error)
	go func() {
		_, err := r.Read(make([]float32, 8))
		done <- err
	}()
	time.Sleep(5 * time.Millisecond)
	r.Close()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Errorf("err %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Close did not wake the reader")
	}
}

func TestStreamCap(t *testing.T) {
	s := NewStream(10, 2, 1) // 10 frames of stereo
	s.Append(make([]float32, 30))
	s.AppendPCM16(make([]byte, 40))
	if s.Seconds() != 1 {
		t.Errorf("kept %v s", s.Seconds())
	}
}

func TestStreamCloseReleasesStorage(t *testing.T) {
	s := NewStream(1000, 2, 30)
	// Span multiple streamBlock chunks with non-aligned writes to test block boundaries.
	totalSamples := streamBlock*2 + 37*2
	pcm := make([]byte, totalSamples*2)
	for i := range totalSamples {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16((i%500)-250)))
	}
	for off := 0; off < len(pcm); {
		step := min(len(pcm)-off, 1234) // odd frame count (617 samples), truncated to even stereo frames
		// Make step a multiple of 4 bytes (2 channels * 2 bytes) so every frame is written cleanly.
		step -= step % 4
		if step == 0 {
			step = len(pcm) - off
		}
		s.AppendPCM16(pcm[off : off+step])
		off += step
	}
	s.Finish()
	r := s.NewReader()
	var got []float32
	buf := make([]float32, 1024)
	for {
		n, err := r.Read(buf)
		got = append(got, buf[:n]...)
		if err == io.EOF {
			break
		}
	}
	if len(got) != totalSamples {
		t.Fatalf("read %d samples across blocks, want %d", len(got), totalSamples)
	}
	for i := range totalSamples {
		want := float32(int16((i%500)-250)) / 32768
		if d := got[i] - want; d > 1e-6 || d < -1e-6 {
			t.Fatalf("sample %d: got %v want %v", i, got[i], want)
		}
	}
	// Seek across block boundaries.
	if err := r.SetPosition(int64(streamBlock/2 + 10)); err != nil {
		t.Fatal(err)
	}
	var one [2]float32
	if n, err := r.Read(one[:]); err != nil || n != 2 {
		t.Fatalf("seek read: %d %v", n, err)
	}
	wantIdx := (streamBlock/2 + 10) * 2
	if want := float32(int16((wantIdx%500)-250)) / 32768; one[0] != want {
		t.Fatalf("after seek sample %d: got %v want %v", wantIdx, one[0], want)
	}

	wantSec := s.Seconds()
	wantLen := r.Len()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	blocksNil := s.blocks == nil
	s.mu.Unlock()
	if !blocksNil {
		t.Fatal("Close did not release stream blocks")
	}
	if s.Seconds() != wantSec || r.Len() != wantLen {
		t.Fatalf("Close lost metadata: sec=%v (want %v), len=%d (want %d)", s.Seconds(), wantSec, r.Len(), wantLen)
	}
	if _, err := r.Read(one[:]); err != io.EOF {
		t.Fatalf("Read after Close: %v, want EOF", err)
	}
}

func TestPlayerPlaysAStream(t *testing.T) {
	var pl Player
	s := NewStream(8000, 1, 0)
	pl.PlayStream("take", s)
	if !pl.Streaming("take") || pl.Current() != "take" {
		t.Fatal("not streaming")
	}
	s.Append(make([]float32, 800))
	if p := pl.Progress("take"); p < 0 || p > 1 {
		t.Errorf("progress %v", p)
	}
	pl.Seek("take", 0.5)
	pl.Stop()
	if pl.Streaming("take") || pl.Current() != "" {
		t.Error("still streaming after Stop")
	}
}
