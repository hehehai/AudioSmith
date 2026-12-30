package neutts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

const maxVoiceCacheBytes int64 = 128 << 20 // 128 MiB LRU cap for cloned .mtv caches

// Executor returns a jobs.Executor that handles tts.synthesize requests for
// NeuTTS Mini 1 through the managed audiosmith-neutts daemon.
func (m *Manager) Executor() jobs.Executor {
	return jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, report func(jobs.Progress), chunk func(json.RawMessage)) (json.RawMessage, error) {
		var p proto.SynthesizeParams
		if err := json.Unmarshal(job.Params, &p); err != nil {
			return nil, &jobs.Error{Code: proto.CodeBadRequest, Message: "params: " + err.Error()}
		}
		res, err := m.Synthesize(ctx, job.ID, p, report, chunk)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	})
}

// Synthesize runs one NeuTTS Mini synthesis request, optionally forwarding
// streamed PCM16LE chunks to chunk and returning native word timings in
// SynthesizeResult.Words.
func (m *Manager) Synthesize(
	ctx context.Context,
	jobID string,
	p proto.SynthesizeParams,
	report func(jobs.Progress),
	chunk func(json.RawMessage),
) (proto.SynthesizeResult, error) {
	var res proto.SynthesizeResult
	if p.Output.Path == "" || !filepath.IsAbs(p.Output.Path) {
		return res, &jobs.Error{Code: proto.CodeBadRequest, Message: "output: an absolute path is required"}
	}
	if strings.TrimSpace(p.Text) == "" {
		return res, &jobs.Error{Code: proto.CodeBadRequest, Message: "text is empty"}
	}
	if !m.Available() {
		return res, &jobs.Error{Code: CodeUnavailable, Message: "audiosmith-neutts helper binary is not available"}
	}

	modelDir := strings.TrimSpace(p.ModelPath)
	if modelDir == "" {
		if m.o.ModelPath == nil {
			return res, &jobs.Error{Code: proto.CodeModelNotDownloaded, Message: "model path is not configured"}
		}
		dir, err := m.o.ModelPath(ctx, p.Model)
		if err != nil {
			if errors.Is(err, core.ErrNotDownloaded) {
				data, _ := json.Marshal(map[string]string{"model": p.Model})
				return res, &jobs.Error{Code: proto.CodeModelNotDownloaded, Message: err.Error(), Data: data}
			}
			return res, &jobs.Error{Code: proto.CodeInternal, Message: err.Error()}
		}
		modelDir = dir
	}

	if err := os.MkdirAll(filepath.Dir(p.Output.Path), 0o755); err != nil {
		return res, &jobs.Error{Code: proto.CodeInternal, Message: fmt.Sprintf("output dir: %v", err)}
	}
	cacheDir := strings.TrimSpace(m.o.CacheDir)
	if cacheDir != "" {
		_ = os.MkdirAll(cacheDir, 0o755)
	}

	var seed int64
	if p.Seed != nil {
		seed = *p.Seed
	}
	voice := strings.TrimSpace(p.Voice)
	refAudio := strings.TrimSpace(p.RefAudio)
	refText := strings.TrimSpace(p.RefText)
	var refLang string
	if refAudio != "" {
		// When cloning from a reference clip, omit preset voice id so the
		// helper uses refAudio/refText cleanly.
		voice = ""
		if refText != "" {
			if rl, ok := ResolveLanguage("", refText, ""); ok && rl != "" {
				refLang = rl
			}
		}
		wavPath, cleanup, err := ensureRefWAV(ctx, refAudio)
		if err != nil {
			return res, err
		}
		if cleanup != nil {
			defer cleanup()
		}
		refAudio = wavPath
	}

	lang, ok := ResolveLanguage(p.Language, p.Text, voice)
	if !ok {
		return res, &jobs.Error{
			Code:    proto.CodeUnsupported,
			Message: fmt.Sprintf("NeuTTS Mini 1 does not support language %q", lang),
		}
	}

	req := synthesizeParams{
		ModelDir:    modelDir,
		DataDir:     m.DataDir(),
		Voice:       voice,
		RefAudio:    refAudio,
		RefText:     refText,
		RefLanguage: refLang,
		Language:    lang,
		Text:        p.Text,
		Seed:        seed,
		Output:      p.Output.Path,
		Stream:      p.Stream && chunk != nil,
		Words:       true,
		CacheDir:    cacheDir,
	}

	if report != nil {
		report(jobs.Progress{Stage: "generating", Fraction: -1})
	}

	seq := 0
	lastRate := 24000
	lastChannels := 1
	streamed := false
	var onChunk func(wireMessage)
	if chunk != nil {
		onChunk = func(msg wireMessage) {
			pcm, err := base64.StdEncoding.DecodeString(msg.PCM16LE)
			if err != nil {
				return
			}
			rate := msg.SampleRate
			if rate <= 0 {
				rate = lastRate
			}
			ch := msg.Channels
			if ch <= 0 {
				ch = lastChannels
			}
			lastRate, lastChannels = rate, ch
			ev := proto.ChunkParams{
				Job:        jobID,
				Seq:        seq,
				SampleRate: rate,
				Channels:   ch,
				Encoding:   "pcm16le",
				Data:       pcm,
				Final:      false,
			}
			if raw, err := json.Marshal(ev); err == nil {
				chunk(raw)
				seq++
				streamed = true
			}
		}
	}

	raw, err := m.call(ctx, methodSynthesize, req, onChunk)
	if err != nil {
		return res, err
	}
	if refAudio != "" && cacheDir != "" {
		pruneVoiceCache(cacheDir, maxVoiceCacheBytes)
	}

	var wres wireSynthesizeResult
	if err := json.Unmarshal(raw, &wres); err != nil {
		return res, &jobs.Error{Code: proto.CodeInternal, Message: "neutts result: " + err.Error()}
	}
	if wres.CutShort && m.o.Logf != nil {
		m.o.Logf("neutts: synthesis for job %s hit 30s sentence limit and was cut short", jobID)
	}

	if streamed && chunk != nil {
		rate := wres.SampleRate
		if rate <= 0 {
			rate = lastRate
		}
		ch := wres.Channels
		if ch <= 0 {
			ch = lastChannels
		}
		if rawFinal, err := json.Marshal(proto.ChunkParams{
			Job:        jobID,
			Seq:        seq,
			SampleRate: rate,
			Channels:   ch,
			Encoding:   "pcm16le",
			Final:      true,
		}); err == nil {
			chunk(rawFinal)
		}
	}

	outPath := wres.Output
	if outPath == "" {
		outPath = p.Output.Path
	}
	rate := wres.SampleRate
	if rate <= 0 {
		rate = 24000
	}
	ch := wres.Channels
	if ch <= 0 {
		ch = 1
	}

	res = proto.SynthesizeResult{
		Output:       outPath,
		Model:        p.Model,
		SampleRate:   rate,
		Channels:     ch,
		Frames:       wres.Frames,
		AudioSeconds: wres.AudioSeconds,
		Seconds:      wres.Seconds,
		RTF:          wres.RTF,
		Seed:         p.Seed,
	}
	if len(wres.Words) > 0 {
		words := make([]proto.Word, 0, len(wres.Words))
		for _, w := range wres.Words {
			if strings.TrimSpace(w.Text) == "" {
				continue
			}
			words = append(words, proto.Word{
				Text:  w.Text,
				Start: w.Start,
				End:   w.End,
			})
		}
		if len(words) > 0 {
			res.Words = words
		}
	}
	if report != nil {
		report(jobs.Progress{Stage: "generating", Fraction: 1, AudioSeconds: res.AudioSeconds})
	}
	return res, nil
}

func isRIFFWave(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	var hdr [12]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return n == 12 && string(hdr[0:4]) == "RIFF" && string(hdr[8:12]) == "WAVE", nil
}

func ensureRefWAV(ctx context.Context, refAudio string) (string, func(), error) {
	isWAV, err := isRIFFWave(refAudio)
	if err != nil {
		return "", nil, &jobs.Error{
			Code:    proto.CodeBadRequest,
			Message: fmt.Sprintf("cannot read reference audio: %v", err),
		}
	}
	if isWAV {
		return refAudio, nil, nil
	}
	f, err := os.CreateTemp("", "audiosmith-neutts-ref-*.wav")
	if err != nil {
		return "", nil, &jobs.Error{Code: proto.CodeInternal, Message: fmt.Sprintf("create temp WAV: %v", err)}
	}
	tmp := f.Name()
	_ = f.Close()
	cleanup := func() { _ = os.Remove(tmp) }

	var errs []string
	if afconvert, err := exec.LookPath("afconvert"); err == nil {
		cmd := exec.CommandContext(ctx, afconvert, "-f", "WAVE", "-d", "LEI16@24000", "-c", "1", refAudio, tmp)
		out, err := cmd.CombinedOutput()
		if err == nil {
			if ok, rerr := isRIFFWave(tmp); rerr == nil && ok {
				return tmp, cleanup, nil
			}
			err = errors.New("afconvert produced invalid WAV")
		}
		errs = append(errs, fmt.Sprintf("afconvert: %v (%s)", err, strings.TrimSpace(string(out))))
	}
	if ffmpeg, err := exec.LookPath("ffmpeg"); err == nil {
		cmd := exec.CommandContext(ctx, ffmpeg, "-y", "-v", "error", "-i", refAudio, "-ac", "1", "-ar", "24000", "-c:a", "pcm_s16le", tmp)
		out, err := cmd.CombinedOutput()
		if err == nil {
			if ok, rerr := isRIFFWave(tmp); rerr == nil && ok {
				return tmp, cleanup, nil
			}
			err = errors.New("ffmpeg produced invalid WAV")
		}
		errs = append(errs, fmt.Sprintf("ffmpeg: %v (%s)", err, strings.TrimSpace(string(out))))
	}
	cleanup()
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	detail := "neither afconvert nor ffmpeg is available"
	if len(errs) > 0 {
		detail = strings.Join(errs, "; ")
	}
	return "", nil, &jobs.Error{
		Code:    proto.CodeBadRequest,
		Message: fmt.Sprintf("failed to convert reference audio to WAV: %s", detail),
	}
}

type cachedMTV struct {
	path    string
	size    int64
	modTime time.Time
}

func pruneVoiceCache(dir string, maxBytes int64) {
	if maxBytes <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []cachedMTV
	var total int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".mtv") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, cachedMTV{
			path:    filepath.Join(dir, e.Name()),
			size:    info.Size(),
			modTime: info.ModTime(),
		})
		total += info.Size()
	}
	if total <= maxBytes || len(files) <= 1 {
		return
	}
	slices.SortFunc(files, func(a, b cachedMTV) int {
		if a.modTime.Before(b.modTime) {
			return -1
		}
		if a.modTime.After(b.modTime) {
			return 1
		}
		return strings.Compare(a.path, b.path)
	})
	for i := 0; i < len(files)-1 && total > maxBytes; i++ {
		if os.Remove(files[i].path) == nil {
			total -= files[i].size
		}
	}
}
