package main

// Real waveform peaks loading and interactive click/drag scrubbing player
// for the Time alignment workbench preview (/align).

import (
	"errors"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/audio"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// alignPeakCacheMax bounds how many imported-file waveforms stay cached in
// memory on /align.
const alignPeakCacheMax = 16

// alignPreviewPeaks returns waveform peaks for the current preview audio and
// whether loading has completed. Existing takes share a.peaks; imported files
// use the bounded alignState cache.
func (a *app) alignPreviewPeaks() ([]float32, bool) {
	takeID := a.alResultTake
	if takeID == "" && a.alSource == alignSourceTake {
		takeID = a.alTakeID
	}
	if takeID != "" {
		if tk := a.findTake(takeID); tk != nil && (a.alAudioPath == "" || a.alAudioPath == a.takeStore.AudioPath(*tk)) {
			peaks, ready := a.getPeaks(tk.ID)
			if !ready {
				a.requestPeaks(tk)
				peaks, ready = a.getPeaks(tk.ID)
			}
			return peaks, ready
		}
	}
	path := a.alAudioPath
	if path == "" {
		return nil, true
	}
	if a.alPeaks != nil {
		if peaks, ready := a.alPeaks[path]; ready {
			return peaks, true
		}
	}
	a.requestAlignPeaks(path)
	if a.alPeaks != nil {
		peaks, ready := a.alPeaks[path]
		return peaks, ready
	}
	return nil, false
}

// requestAlignPeaks computes waveform peaks for a local audio/video file off
// the UI thread. Native formats (WAV, OGG) decode in Go; other containers fall
// back to engine media.decode into a temporary WAV that is deleted at once.
func (a *app) requestAlignPeaks(path string) {
	if path == "" {
		return
	}
	if a.alPeaks != nil {
		if _, ok := a.alPeaks[path]; ok {
			return
		}
	}
	if a.alPeaksPending == nil {
		a.alPeaksPending = map[string]bool{}
	}
	if a.alPeaksPending[path] {
		return
	}
	a.alPeaksPending[path] = true
	lib := a.lib
	a.background(func() {
		if lib != nil && lib.peakSlots != nil {
			lib.peakSlots <- struct{}{}
		}
		p, err := audio.Peaks(path, peakCount)
		if lib != nil && lib.peakSlots != nil {
			<-lib.peakSlots
		}
		if err == nil {
			a.post(func() { a.storeAlignPeaks(path, p) })
			return
		}
		if errors.Is(err, os.ErrNotExist) || isWAVPath(path) {
			a.post(func() { a.storeAlignPeaks(path, []float32{}) })
			return
		}
		a.post(func() { a.decodeAlignPeaks(path) })
	})
}

func (a *app) decodeAlignPeaks(path string) {
	if a.lib == nil || a.lib.sched == nil {
		a.storeAlignPeaks(path, []float32{})
		return
	}
	tmp := a.workPath("align-wave")
	lib := a.lib
	a.engineDecode(path, tmp, func(_ float64, err error) {
		if err != nil {
			os.Remove(tmp)
			a.storeAlignPeaks(path, []float32{})
			return
		}
		a.background(func() {
			defer os.Remove(tmp)
			if lib != nil && lib.peakSlots != nil {
				lib.peakSlots <- struct{}{}
			}
			p, err := audio.Peaks(tmp, peakCount)
			if lib != nil && lib.peakSlots != nil {
				<-lib.peakSlots
			}
			if err != nil {
				p = []float32{}
			}
			a.post(func() { a.storeAlignPeaks(path, p) })
		})
	})
}

func (a *app) storeAlignPeaks(path string, peaks []float32) {
	delete(a.alPeaksPending, path)
	if a.alPeaks == nil {
		a.alPeaks = make(map[string][]float32, 4)
	}
	if _, exists := a.alPeaks[path]; !exists {
		if len(a.alPeaksOrder) >= alignPeakCacheMax {
			evict := a.alPeaksOrder[0]
			a.alPeaksOrder = a.alPeaksOrder[1:]
			delete(a.alPeaks, evict)
		}
		a.alPeaksOrder = append(a.alPeaksOrder, path)
	}
	a.alPeaks[path] = peaks
}

// alignPosSig returns the fine-grained playback/scrub revision signal used to
// refresh the waveform, time clock, and live word highlight without rebuilding
// the waveform element itself during pointer drags.
func (a *app) alignPosSig() *ui.Signal[int] {
	if a.alPosRev == nil {
		a.alPosRev = ui.NewSignal(0)
	}
	return a.alPosRev
}

func (a *app) bumpAlignPos() {
	sig := a.alignPosSig()
	sig.Set(sig.Peek() + 1)
}

// alignScrubTo updates the scrubbed fraction (0..1) and seeks playback.
// When play is true it also ensures playback is loaded and running.
func (a *app) alignScrubTo(frac float32, play bool) {
	frac = min(max(frac, 0), 1)
	a.alScrubFrac = frac
	if a.alAudioPath == "" || a.alignDuration() <= 0 {
		return
	}
	id := a.alignPlayID()
	if play {
		if err := a.pl.Play(id, a.alAudioPath); err != nil {
			a.toastWarn(i18n.T("Cannot play: %v", err))
			return
		}
	}
	if a.pl.Current() == id {
		a.pl.Seek(id, frac)
	}
}

// alignWaveform renders a real waveform scrub bar with click-to-seek and
// drag-to-scrub support. While playing, it schedules animation frames only
// when the window is visible.
func (a *app) alignWaveform(id string, dur float64) {
	c := ui.Current()
	t := curTheme(c)
	disabled := a.alAudioPath == "" || dur <= 0
	peaks, ready := a.alignPreviewPeaks()
	posSig := a.alignPosSig()

	w := ui.ButtonBase().Key("align-waveform").
		Style(s.Grow(1), s.MinWidth(px(t, 120)), s.Height(px(t, 42)), s.Radius(px(t, radiusControl))).
		Label(i18n.T("Waveform")).Tooltip(i18n.T("Click or drag to seek")).Disabled(disabled)
	if !disabled {
		w.Style(s.Cursor(s.CursorPointer))
	}

	ui.Effect(func() {
		_ = posSig.Get()
		w.Repaint()
	})

	w.OnPointer(func(ev ui.PointerEvent) {
		if disabled {
			return
		}
		frac := min(max(ev.X/max(w.Bounds().W, 1), 0), 1)
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Button != 0 {
				return
			}
			a.alScrubbing = true
			a.alignScrubTo(frac, true)
			a.bumpAlignPos()
		case ui.PointerMove:
			if !a.alScrubbing || ev.Button != 0 {
				return
			}
			a.alignScrubTo(frac, false)
			a.bumpAlignPos()
		case ui.PointerRelease:
			if !a.alScrubbing {
				return
			}
			a.alScrubbing = false
			a.alignScrubTo(frac, true)
			a.bumpAlignPos()
		case ui.PointerCancel:
			if !a.alScrubbing {
				return
			}
			a.alScrubbing = false
			a.bumpAlignPos()
		}
	})

	played := s.Palette.Accent
	muted := s.Palette.TextMuted.Alpha(0.45)
	pl := &a.pl
	hiddenSig := c.WindowHidden()

	w.Draw(func(p *ui.Painter, r ui.Rect) {
		var progress float32
		hasPlayhead := false
		if a.alScrubbing {
			progress = min(max(a.alScrubFrac, 0), 1)
			hasPlayhead = dur > 0
		} else if pl.Current() == id {
			progress = min(max(pl.Progress(id), 0), 1)
			hasPlayhead = dur > 0
		}

		if !ready {
			step := r.W / peakCount
			bar := max(step*0.6, 1)
			for i := range peakCount {
				p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + r.H/2 - 1, W: bar, H: 2}, muted.Alpha(0.5), bar/2)
			}
		} else if n := len(peaks); n == 0 {
			cy := r.Y + r.H/2
			splitX := r.X + r.W*progress
			if progress > 0 {
				p.Line(r.X, cy, splitX, cy, 2, played)
			}
			p.Line(splitX, cy, r.X+r.W, cy, 2, muted)
		} else {
			padY := float32(4)
			usableH := max(r.H-2*padY, 4)
			step := r.W / float32(n)
			bar := max(step*0.6, 1)
			for i, v := range peaks {
				h := max(v*usableH, 2)
				x := r.X + float32(i)*step
				color := muted
				if float32(i)/float32(n) < progress {
					color = played
				}
				p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: bar, H: h}, color, bar/2)
			}
		}

		if hasPlayhead {
			pxX := r.X + progress*r.W
			p.Line(pxX, r.Y+2, pxX, r.Y+r.H-2, 1.5, played)
		}

		hidden := hiddenSig != nil && hiddenSig.Peek()
		if pl.Playing(id) && !hidden {
			p.AnimationFrame()
		}
	})
}

// alignFollowBlockSize caps how many words share one block-level Memo in
// alignFollowView (matching uint32 bitmask width), keeping 60 Hz scrub
// fan-out bounded to at most 32 words on boundary crossings and 0 within a word.
const alignFollowBlockSize = 32

type alignBlockState struct {
	phase  int8   // 0=all unread, 1=mixed/active, 2=all read
	active int    // local active word index in [0, len(block)), or -1
	read   uint32 // bit i set when pos >= block[i].End
}

func alignWordsBounds(words []core.Word) (minStart, maxEnd float64) {
	if len(words) == 0 {
		return 0, 0
	}
	minStart, maxEnd = words[0].Start, words[0].End
	for _, w := range words[1:] {
		if w.Start < minStart {
			minStart = w.Start
		}
		if w.End > maxEnd {
			maxEnd = w.End
		}
	}
	return minStart, maxEnd
}

func evalAlignBlockState(block []core.Word, offset int, pos float64, segActive int, minStart, maxEnd float64) alignBlockState {
	localActive := -1
	if segActive >= offset && segActive < offset+len(block) {
		localActive = segActive - offset
	}
	if pos < 0 {
		return alignBlockState{phase: 0, active: -1}
	}
	if localActive < 0 && pos < minStart {
		return alignBlockState{phase: 0, active: -1}
	}
	if localActive < 0 && pos >= maxEnd {
		return alignBlockState{phase: 2, active: -1}
	}
	var mask uint32
	for i, w := range block {
		if pos >= w.End {
			mask |= 1 << uint(i)
		}
	}
	return alignBlockState{phase: 1, active: localActive, read: mask}
}

func (st alignBlockState) wordState(localIdx int) int {
	if st.active == localIdx {
		return 1
	}
	if st.phase == 2 || (st.read&(1<<uint(localIdx))) != 0 {
		return 2
	}
	return 0
}

// activeSegmentIndex returns the index of the timeline segment containing pos, or -1.
func activeSegmentIndex(segs []core.Segment, pos float64) int {
	if pos < 0 {
		return -1
	}
	for i, seg := range segs {
		if pos >= seg.Start && pos < seg.End {
			return i
		}
	}
	return -1
}
