package services

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/analysis"
	"github.com/hehehai/AudioSmith/internal/dsp/dynamics"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

const (
	MusicSoft     = "soft"
	MusicStandard = "standard"
	MusicVocals   = "vocals"
)

// MusicPreset returns editable defaults. The original is never rendered as
// another take: it is the A side of every level-matched preview.
func MusicPreset(name string) core.MusicPolish {
	opt := core.MusicPolish{Preset: name}
	switch name {
	case MusicSoft:
		opt.Resonance, opt.DeEss, opt.Soften = 100, 100, 100
	case MusicStandard:
		opt.Resonance, opt.DeEss, opt.Soften = 62, 52, 45
	case MusicVocals:
		opt.Resonance, opt.DeEss, opt.Soften = 68, 80, 35
	}
	return opt
}

// MusicPreview owns two temporary, level-matched PCM24 mixes. Close after
// stopping playback. Saving copies B; neither audition file is a library take.
type MusicPreview struct {
	dir            string
	source         core.Take
	recipe         core.MusicPolish
	rate, channels int
	Scan           analysis.MusicScan
	Original, A, B loudness.Stats
}

func (p *MusicPreview) Path(original bool) string {
	if original {
		return filepath.Join(p.dir, "A.wav")
	}
	return filepath.Join(p.dir, "B.wav")
}
func (p *MusicPreview) Close() {
	if p != nil && p.dir != "" {
		_ = os.RemoveAll(p.dir)
	}
}

func (s *Music) sourceTake(ctx context.Context, id string) (core.Take, error) {
	if err := ctx.Err(); err != nil {
		return core.Take{}, err
	}
	tk, err := s.takes.Get(ctx, id)
	if err != nil {
		return core.Take{}, err
	}
	if tk.Music == nil && tk.Origin != core.TakeMusic {
		return core.Take{}, core.ErrInvalid
	}
	return tk, nil
}

// Only one FFT pass at a time, including when a user closes and immediately
// reopens the dialog while a cancellation is working its way through disk I/O.
var musicDSP = make(chan struct{}, 1)

func (s *Music) Preview(ctx context.Context, tmp, id string, opt core.MusicPolish) (*MusicPreview, error) {
	select {
	case musicDSP <- struct{}{}:
		defer func() { <-musicDSP }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	tk, err := s.sourceTake(ctx, id)
	if err != nil {
		return nil, err
	}
	opt.SourceID = id
	return previewWAV(ctx, tmp, s.AudioPath(tk), tk, opt)
}

// PreviewFile runs the same offline DSP polish pass on a standalone WAV file
// (such as an audio clip in the MCP sandbox). The returned preview cannot be
// saved as a library take; copy Path(false) and Close when done.
func (s *Music) PreviewFile(ctx context.Context, tmp, path string, opt core.MusicPolish) (*MusicPreview, error) {
	select {
	case musicDSP <- struct{}{}:
		defer func() { <-musicDSP }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return previewWAV(ctx, tmp, path, core.Take{}, opt)
}

func previewWAV(ctx context.Context, tmp, path string, tk core.Take, opt core.MusicPolish) (*MusicPreview, error) {
	src, err := wav.Open(path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	fm := src.Format()
	if src.Frames() <= 0 || src.Seconds() > 600 || fm.Rate < 16000 || fm.Rate > 96000 || fm.Channels > 2 {
		return nil, fmt.Errorf("music: %w", dsp.ErrFormat)
	}
	if tmp != "" {
		if err := os.MkdirAll(tmp, 0700); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp(tmp, "music-")
	if err != nil {
		return nil, err
	}
	p := &MusicPreview{dir: dir, source: tk, recipe: opt, rate: fm.Rate, channels: fm.Channels}
	ok := false
	defer func() {
		if !ok {
			p.Close()
		}
	}()
	// Intermediate float32 + both PCM24 sides, independent of source depth.
	if err = checkFree("music preview", dir, src.Frames()*int64(10*p.channels)+4096); err != nil {
		return nil, err
	}
	wet := filepath.Join(dir, "work.wav")
	defer os.Remove(wet)
	if err = p.process(ctx, src, wet); err != nil {
		return nil, err
	}
	mixed, err := wav.Open(wet)
	if err != nil {
		return nil, err
	}
	defer mixed.Close()
	if mixed.Frames() != src.Frames() {
		return nil, io.ErrUnexpectedEOF
	}
	ga, gb := musicMatch(p.Original, p.B)
	if p.A, err = musicGain(ctx, src, p.Path(true), ga); err != nil {
		return nil, err
	}
	if p.B, err = musicGain(ctx, mixed, p.Path(false), gb); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	ok = true
	return p, nil
}

// NormalizePreview normalizes the processed B mix of p to -16 LUFS (Podcast
// target) in place and updates p.B with the resulting loudness measurements.
func (s *Music) NormalizePreview(ctx context.Context, p *MusicPreview) error {
	if p == nil || p.dir == "" {
		return core.ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := p.Path(false)
	buf, fm, err := wav.ReadFile(path)
	if err != nil {
		return err
	}
	norm, rep := loudness.Normalize(buf, loudness.Podcast, loudness.NormalizeOptions{})
	enc := fm.Encoding
	if enc != wav.PCM16 && enc != wav.PCM24 && enc != wav.Float32 {
		enc = wav.PCM24
	}
	if err := wav.WriteFile(path, norm, enc, wav.Options{Dither: enc != wav.Float32}); err != nil {
		return err
	}
	p.B = rep.After
	return nil
}

func (p *MusicPreview) process(ctx context.Context, src *wav.File, path string) error {
	opt := p.recipe
	tone := analysis.Tone{Resonance: float64(opt.Resonance) / 100, DeEss: float64(opt.DeEss) / 100, Soften: float64(opt.Soften) / 100}
	ratio := 1.
	switch opt.Preset {
	case MusicSoft: // the matched, uncompressed soft reference
	case MusicStandard:
		ratio = 1.24
	case MusicVocals:
		ratio = 1.36
		tone.Presence = 1
	default:
		return core.ErrInvalid
	}
	comp := dynamics.NewCompressor(p.rate, p.channels, dynamics.CompressorParams{Ratio: ratio, ThresholdDB: -15, KneeDB: 6, AttackMs: 22, ReleaseMs: 160, RMSMs: 18})
	r, err := src.Stream(0, -1)
	if err != nil {
		return err
	}
	fm := src.Format()
	fm.Encoding = wav.Float32
	w, err := wav.Create(path, fm, wav.Options{})
	if err != nil {
		return err
	}
	defer w.Abort()
	in, out := loudness.NewMeter(p.rate, p.channels, loudness.Options{}), loudness.NewMeter(p.rate, p.channels, loudness.Options{})
	p.Scan, err = analysis.Music(ctx, p.rate, p.channels, int(src.Frames()), tone, func(x []float32) error {
		n, err := r.Read(x)
		if err != nil {
			return err
		}
		if n != len(x) {
			return io.ErrUnexpectedEOF
		}
		in.Write(x)
		return nil
	}, func(x []float32) error {
		comp.Process(x)
		out.Write(x)
		return w.Write(x)
	})
	if err != nil {
		return err
	}
	p.Original, p.B = in.Stats(), out.Stats()
	return w.Close()
}

// Keep the source's integrated level if possible. Rather than letting a
// limiter bias A/B, lower BOTH sides to respect the tighter −1.5 dBTP cap.
// Protect silence/near-silence from extreme gain when gating excludes music.
func musicMatch(a, b loudness.Stats) (float64, float64) {
	d := 0.
	if a.Integrated > loudness.Floor && b.Integrated > loudness.Floor {
		d = math.Max(-9, math.Min(9, a.Integrated-b.Integrated))
	}
	trim := min(0., -1.501-a.TruePeak, -1.501-b.TruePeak-d)
	return trim, trim + d
}

func musicGain(ctx context.Context, src *wav.File, path string, db float64) (loudness.Stats, error) {
	var empty loudness.Stats
	fm := src.Format()
	fm.Encoding = wav.PCM24
	r, err := src.Stream(0, -1)
	if err != nil {
		return empty, err
	}
	w, err := wav.Create(path, fm, wav.Options{Dither: true})
	if err != nil {
		return empty, err
	}
	defer w.Abort()
	gain := float32(dsp.Amp(db))
	meter := loudness.NewMeter(fm.Rate, fm.Channels, loudness.Options{})
	buf := make([]float32, 4096*fm.Channels)
	for w.Frames() < src.Frames() {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		n, err := r.Read(buf)
		if err != nil {
			return empty, err
		}
		dsp.Gain(buf[:n], gain)
		meter.Write(buf[:n])
		if err := w.Write(buf[:n]); err != nil {
			return empty, err
		}
	}
	return meter.Stats(), w.Close()
}

// SavePreview takes a fresh library identity. Do not regenerate, edit the
// source recipe, or lose model attribution. Never reuse a path, even when a
// stale take is selected or a save is interrupted.
func (s *Music) SavePreview(ctx context.Context, p *MusicPreview) (core.Take, error) {
	if p == nil || p.dir == "" {
		return core.Take{}, core.ErrInvalid
	}
	tk, err := s.sourceTake(ctx, p.source.ID)
	if err != nil {
		return core.Take{}, err
	}
	if tk.File != p.source.File || tk.Model != p.source.Model || tk.Credit != p.source.Credit {
		return core.Take{}, core.ErrInvalid
	}
	recipe := p.recipe
	meta := core.TakeMusicMeta{Prompt: tk.Text}
	if tk.Music != nil {
		meta = *tk.Music
	}
	meta.Polish = &recipe
	tk.Music = &meta
	tk.CreatedAt = s.now()
	tk.ID = core.NewID(tk.CreatedAt)
	tk.File = tk.ID + ".wav"
	tk.Starred = false
	tk.JobID = ""
	tk.GenSeconds = 0
	tk.SampleRate, tk.AudioSeconds = p.rate, p.Scan.Seconds
	in, err := os.Open(p.Path(false))
	if err != nil {
		return core.Take{}, err
	}
	defer in.Close()
	stat, err := in.Stat()
	if err != nil {
		return core.Take{}, err
	}
	if err = checkFree("music take", s.takes.AudioDir(), stat.Size()); err != nil {
		return core.Take{}, err
	}
	path := s.AudioPath(tk)
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return core.Take{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
		}
	}()
	n, err := io.Copy(out, ctxReader{ctx, in})
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return core.Take{}, err
	}
	if n != stat.Size() {
		return core.Take{}, io.ErrUnexpectedEOF
	}
	if err = ctx.Err(); err != nil {
		return core.Take{}, err
	}
	tk.Render = &core.TakeRender{Bits: 24, Channels: p.channels, Bytes: n, Master: "music-" + recipe.Preset}
	if err = s.takes.Put(ctx, tk); err != nil {
		return core.Take{}, err
	}
	ok = true
	if s.bus != nil {
		s.bus.Publish(core.TakeCreated{Take: tk})
	}
	return tk, nil
}
