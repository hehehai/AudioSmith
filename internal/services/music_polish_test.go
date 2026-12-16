package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp"
	"github.com/hehehai/AudioSmith/internal/dsp/loudness"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/store/sqlitestore"
)

func musicSource(t *testing.T) (*Music, core.Take) {
	t.Helper()
	st, err := sqlitestore.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := newMusic(Config{Store: st, Now: time.Now, Bus: core.NewBus()})
	tk := core.Take{ID: "song", File: "song.wav", CreatedAt: time.Now(), Text: "folk", Credit: "example", Seed: 18, Model: "test", Language: "zh", Origin: core.TakeMusic, Music: &core.TakeMusicMeta{Lyrics: "[Verse]\n灯火看完", BPM: 85, ScoreABC: "X:1"}, Starred: true, Duration: 10}
	if err := st.Takes().Put(t.Context(), tk); err != nil {
		t.Fatal(err)
	}
	return s, tk
}

func TestMusicPolishAB(t *testing.T) {
	s, tk := musicSource(t)
	x := dsp.New(48000, 2, 24001)
	for i := range x.Frames() {
		sec := float64(i) / 48000
		x.Samples[2*i] = float32(.3*math.Sin(2*math.Pi*2800*sec) + .17*math.Sin(2*math.Pi*500*sec))
		x.Samples[2*i+1] = x.Samples[2*i]
	}
	x.Samples[200] = 1.01
	if err := wav.WriteFile(s.AudioPath(tk), x, wav.Float32, wav.Options{}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.AudioPath(tk))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	opt := MusicPreset(MusicSoft)
	opt.DeEss = 42
	p, err := s.Preview(t.Context(), tmp, tk.ID, opt)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Scan.FullScale != 1 || math.Abs(p.Scan.NarrowHz-2800) > 15 || p.Original.TruePeak <= 0 {
		t.Fatalf("scan %+v", p)
	}
	a, _, err := wav.ReadFile(p.Path(true))
	if err != nil {
		t.Fatal(err)
	}
	b, fm, err := wav.ReadFile(p.Path(false))
	if err != nil {
		t.Fatal(err)
	}
	if a.Frames() != x.Frames() || b.Frames() != x.Frames() || fm.Encoding != wav.PCM24 || reflect.DeepEqual(a, b) {
		t.Fatal("bad A/B")
	}
	ma, mb := loudness.Measure(a), loudness.Measure(b)
	if ma.TruePeak > -1.5 || mb.TruePeak > -1.5 || math.Abs(ma.Integrated-mb.Integrated) > .05 {
		t.Fatal(ma, mb)
	}
	saved, err := s.SavePreview(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.takes.Get(t.Context(), saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ID == tk.ID || stored.File == tk.File || stored.Starred || stored.Credit != tk.Credit || stored.Model != tk.Model || stored.Seed != tk.Seed || stored.Music.Polish.SourceID != tk.ID || stored.Music.Polish.DeEss != 42 || stored.Render.Bits != 24 || stored.Music.ScoreABC != tk.Music.ScoreABC || stored.Music.Lyrics != tk.Music.Lyrics {
		t.Fatalf("metadata %+v", stored)
	}
	p.Close()
	if _, err := os.Stat(s.AudioPath(saved)); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(s.AudioPath(tk))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("overwrote original")
	}
	original, err := s.takes.Get(t.Context(), tk.ID)
	if err != nil || original.Music.Polish != nil || !original.Starred {
		t.Fatal(original, err)
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestMusicPolishCancelAndFailure(t *testing.T) {
	s, tk := musicSource(t)
	writeMusicToneWAV(t, s.AudioPath(tk), 16000, .1)
	tmp := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Preview(ctx, tmp, tk.ID, MusicPreset(MusicStandard)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	opt := MusicPreset(MusicVocals)
	opt.Resonance = -1
	if _, err := s.Preview(t.Context(), tmp, tk.ID, opt); err == nil {
		t.Fatal("negative strength")
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	p, err := s.Preview(t.Context(), tmp, tk.ID, MusicPreset(MusicVocals))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := s.SavePreview(ctx, p); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := s.Delete(t.Context(), tk.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePreview(t.Context(), p); err == nil {
		t.Fatal("saved stale preview")
	}
}

type musicASR struct {
	jobs.Scheduler
	job       jobs.Job
	cancel    context.CancelFunc
	cancelled bool
}

func (a *musicASR) Submit(ctx context.Context, spec jobs.Spec) (string, error) {
	a.job.Spec = spec
	if a.cancel != nil {
		a.cancel()
	}
	return "1", nil
}
func (a *musicASR) Get(ctx context.Context, id string) (jobs.Job, error) { return a.job, ctx.Err() }
func (a *musicASR) Cancel(ctx context.Context, id string) error          { a.cancelled = true; return nil }

func TestMusicLyricsLocal(t *testing.T) {
	s, tk := musicSource(t)
	q := &musicASR{}
	s.modelPath = func(ctx context.Context, repo string) (string, error) {
		if repo == "offline" {
			return "/local", nil
		}
		return "", core.ErrNotDownloaded
	}
	if _, err := s.CheckLyrics(t.Context(), q, tk.ID, []string{"absent"}); !errors.Is(err, core.ErrNotDownloaded) || q.job.Kind != "" {
		t.Fatal(err, q)
	}
	q.job.State = jobs.StateSucceeded
	q.job.Result = json.RawMessage(`{"text":"灯看望。"}`)
	r, err := s.CheckLyrics(t.Context(), q, tk.ID, []string{"absent", "offline"})
	if err != nil || !reflect.DeepEqual(r.Differences, []LyricDifference{{2, "火", ""}, {2, "完", "望"}}) {
		t.Fatal(r, err)
	}
	var p proto.TranscribeParams
	if err := json.Unmarshal(q.job.Params, &p); err != nil || q.job.Kind != proto.MethodSTTTranscribe || q.job.Lane != jobs.LaneGPU || p.Model != "offline" || p.ModelPath != "/local" || p.Prompt != "" || p.Audio != s.AudioPath(tk) || p.Language != "zh" {
		t.Fatal(p, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q.cancel = cancel
	if _, err := s.CheckLyrics(ctx, q, tk.ID, []string{"offline"}); !errors.Is(err, context.Canceled) || !q.cancelled {
		t.Fatal(q, err)
	}
}

func TestMusicLyricsBounds(t *testing.T) {
	r, err := compareLyrics(t.Context(), "[Verse 1]\nHello, WORLD!", "hello dark world.")
	if err != nil || !reflect.DeepEqual(r.Differences, []LyricDifference{{2, "", "dark"}}) {
		t.Fatal(r, err)
	}
	r, err = compareLyrics(t.Context(), strings.Repeat("你", 3000), "我")
	if err != nil || !r.Truncated || len(r.Differences) != 8 {
		t.Fatal(r, err)
	}
}

func TestMusicPreviewFileAndNormalize(t *testing.T) {
	s, _ := musicSource(t)
	wavPath := t.TempDir() + "/clip.wav"
	x := dsp.New(48000, 2, 48000)
	for i := range x.Frames() {
		sec := float64(i) / 48000
		v := float32(0.05 * math.Sin(2*math.Pi*440*sec))
		x.Samples[2*i] = v
		x.Samples[2*i+1] = v
	}
	if err := wav.WriteFile(wavPath, x, wav.PCM16, wav.Options{}); err != nil {
		t.Fatal(err)
	}
	p, err := s.PreviewFile(t.Context(), t.TempDir(), wavPath, MusicPreset(MusicStandard))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Original.Integrated > -20 {
		t.Fatalf("expected quiet input, got %.2f LUFS", p.Original.Integrated)
	}
	if err := s.NormalizePreview(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	if math.Abs(p.B.Integrated-loudness.Podcast.Integrated) > 1.5 {
		t.Fatalf("expected normalized loudness near %.1f LUFS, got %.2f", loudness.Podcast.Integrated, p.B.Integrated)
	}
}
