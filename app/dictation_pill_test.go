package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dictation"
)

// A covered pill and a hidden main window are independent. Progress
// arrives between frames; only the shown pill should rebuild for it.
func TestDictationPillHiddenProgress(t *testing.T) {
	m := newM2Test(t)
	a := m.a
	m.tt.SetWindowHidden(true)
	m.keys.press(t, defaultAcc)
	pill := ui.NewTester(a.pillView, pillWinWidth, pillWinHeight)
	pill.Frame()
	rev := a.dictPill.rev.Peek
	before := rev()
	pill.Advance(200 * time.Millisecond)
	if rev() == before || !pill.HasText("Listening…") || !a.dictTray.recording || !m.keys.has("Escape") {
		t.Fatalf("listening with main window hidden: %q", pill.Texts())
	}

	pill.SetWindowHidden(true)
	before = rev()
	pill.Advance(time.Second)
	start := pill.Stats()
	m.keys.press(t, defaultAcc)
	r, _ := transcribeReq(t, m.eng)
	for i := range 128 {
		m.eng.progress(r.ID, "transcribing", float64(i)/128, 0)
	}
	end := pill.Stats()
	if rev() != before || end.Made != start.Made || end.Restyled != start.Restyled || end.Frames != start.Frames {
		t.Fatalf("covered pill: %d refreshes, %d new nodes, %d style changes, %d frames", rev()-before,
			end.Made-start.Made, end.Restyled-start.Restyled, end.Frames-start.Frames)
	}
	pill.SetWindowHidden(false)
	if rev() != before+1 || !pill.HasText("Transcribing…") || pill.HasText("Stop") {
		t.Fatalf("uncovered: %d refreshes, %q", rev()-before, pill.Texts())
	}

	pill.SetWindowHidden(true)
	before = rev()
	m.finishDictation(t, "hello there", "en")
	if a.dict.phase != dictInserted || len(m.sys.Pastes) != 1 || m.keys.has("Escape") || a.dictTray.recording {
		t.Fatalf("delivery while covered: phase %v, pasted %v", a.dict.phase, m.sys.Pastes)
	}
	if rev() != before {
		t.Fatal("delivery refreshed the covered pill")
	}
	pill.SetWindowHidden(false)
	if rev() != before+1 || !pill.HasText("Inserted") || !pill.HasText(a.dict.text) {
		t.Fatalf("uncovered after delivery: %d refreshes, %q", rev()-before, pill.Texts())
	}

	// Hide need not produce a native occlusion event. On the next
	// shortcut, permission failure precedes showPill and has no timer.
	a.dictHide()
	before = rev()
	a.dictRefresh()
	if rev() != before {
		t.Fatal("refreshed after explicit hide")
	}
	m.sys.Mic = dictation.PermissionDenied
	m.keys.press(t, defaultAcc)
	pill.Frame()
	if rev() != before+1 || !pill.HasText("Dictation failed") || pill.HasText("Inserted") {
		t.Fatalf("reopened: %d refreshes, %q", rev()-before, pill.Texts())
	}
}
