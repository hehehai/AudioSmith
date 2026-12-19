package audio

import (
	"path/filepath"
	"testing"
)

func BenchmarkStreamAppend60s(b *testing.B) {
	chunk := make([]byte, 2400*2) // 0.1s mono 24kHz pcm16le
	b.ReportAllocs()
	for b.Loop() {
		s := NewStream(24000, 1, 60)
		for range 600 {
			s.AppendPCM16(chunk)
		}
		_ = s.Close()
	}
}

func BenchmarkPeaks(b *testing.B) {
	path := filepath.Join(b.TempDir(), "wave.wav")
	writeWAV(b, path, 48000, 48000*60+17)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Peaks(path, 160); err != nil {
			b.Fatal(err)
		}
	}
}
