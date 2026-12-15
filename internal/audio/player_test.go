package audio

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makeTestWAV(rate int, dur time.Duration) []byte {
	n := max(int(float64(rate)*dur.Seconds()), 1)
	dataLen := n * 2 // 16-bit mono
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate*2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(dataLen))
	samples := make([]byte, dataLen)
	buf.Write(samples)
	return buf.Bytes()
}

func writeTestWAV(t *testing.T, name string, dur time.Duration) (string, []byte) {
	t.Helper()
	b := makeTestWAV(16000, dur)
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p, b
}

func waitEnd(t *testing.T, ch <-chan struct{}, msg string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", msg)
	}
}

func TestPlayerNaturalEndAndReplay(t *testing.T) {
	wavPath, _ := writeTestWAV(t, "short.wav", 80*time.Millisecond)

	var pl Player
	defer pl.Stop()
	ended := make(chan struct{}, 4)
	pl.SetOnEnd(func() { ended <- struct{}{} })

	if err := pl.Toggle("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("t1") || !pl.Active() {
		t.Fatalf("expected Playing(t1)=true after Toggle")
	}

	waitEnd(t, ended, "first natural end")
	if pl.Playing("t1") || pl.Active() {
		t.Fatalf("expected Playing(t1)=false after natural end")
	}
	if !pl.FinishEnded() {
		t.Fatalf("expected FinishEnded()=true after natural end")
	}
	if pos := pl.Position(); pos != 0 {
		t.Fatalf("Position after FinishEnded = %v, want 0", pos)
	}
	if prog := pl.Progress("t1"); prog != 0 {
		t.Fatalf("Progress after FinishEnded = %v, want 0", prog)
	}

	// Second click replays from start cleanly without conflict.
	if err := pl.Toggle("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("t1") {
		t.Fatalf("expected Playing(t1)=true on replay Toggle")
	}
	waitEnd(t, ended, "second natural end")
	if pl.Playing("t1") {
		t.Fatalf("expected Playing(t1)=false after second natural end")
	}
}

func TestPlayerTogglePlayAndToggleCurrentAtEOF(t *testing.T) {
	wavPath, _ := writeTestWAV(t, "clip.wav", 90*time.Millisecond)

	var pl Player
	defer pl.Stop()
	ended := make(chan struct{}, 4)
	pl.SetOnEnd(func() { ended <- struct{}{} })

	// Toggle when paused near EOF must rewind and play to natural end.
	if err := pl.Toggle("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	if err := pl.Toggle("t1", wavPath); err != nil { // pause
		t.Fatal(err)
	}
	if pl.Playing("t1") {
		t.Fatalf("expected paused")
	}
	pl.SeekTo(pl.Duration())
	if err := pl.Toggle("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("t1") {
		t.Fatalf("expected Toggle at EOF to replay")
	}
	waitEnd(t, ended, "Toggle at EOF replay end")

	// Play at EOF without FinishEnded must also rewind cleanly.
	if err := pl.Play("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("t1") {
		t.Fatalf("expected Play at EOF to replay")
	}
	waitEnd(t, ended, "Play at EOF replay end")

	// ToggleCurrent at EOF must rewind cleanly.
	if !pl.ToggleCurrent() || !pl.Playing("t1") {
		t.Fatalf("expected ToggleCurrent at EOF to replay")
	}
	waitEnd(t, ended, "ToggleCurrent at EOF replay end")
}

func TestPlayerPreviewNaturalEndClearsCurrent(t *testing.T) {
	_, wavBytes := writeTestWAV(t, "pv.wav", 80*time.Millisecond)

	var pl Player
	defer pl.Stop()
	ended := make(chan struct{}, 2)
	pl.SetOnEnd(func() { ended <- struct{}{} })

	if err := pl.PlayPreview("pv1", wavBytes, "", 0); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("pv1") || pl.Current() != "pv1" {
		t.Fatalf("expected preview playing")
	}
	waitEnd(t, ended, "preview natural end")
	if !pl.FinishEnded() {
		t.Fatalf("expected FinishEnded=true for preview")
	}
	if pl.Current() != "" || pl.Playing("pv1") {
		t.Fatalf("expected preview cleared after FinishEnded, got current=%q", pl.Current())
	}

	// Re-playing the preview works cleanly.
	if err := pl.PlayPreview("pv1", wavBytes, "", 0); err != nil {
		t.Fatal(err)
	}
	if !pl.Playing("pv1") {
		t.Fatalf("expected preview to replay cleanly")
	}
	waitEnd(t, ended, "second preview natural end")
}

func TestPlayerStopCancelsNaturalEnd(t *testing.T) {
	wavPath, _ := writeTestWAV(t, "long.wav", 600*time.Millisecond)

	var pl Player
	defer pl.Stop()
	ended := make(chan struct{}, 1)
	pl.SetOnEnd(func() { ended <- struct{}{} })

	if err := pl.Toggle("t1", wavPath); err != nil {
		t.Fatal(err)
	}
	pl.Stop()
	if pl.FinishEnded() {
		t.Fatalf("FinishEnded after Stop should be false")
	}
	select {
	case <-ended:
		t.Fatalf("OnEnd should not fire after Stop")
	case <-time.After(150 * time.Millisecond):
	}
}
