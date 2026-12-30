package neutts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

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
	if refAudio != "" {
		// When cloning from a reference clip, omit preset voice id so the
		// helper uses refAudio/refText cleanly.
		voice = ""
	}

	req := synthesizeParams{
		ModelDir: modelDir,
		DataDir:  m.DataDir(),
		Voice:    voice,
		RefAudio: refAudio,
		RefText:  refText,
		Language: ResolveLanguage(p.Language, p.Text, voice),
		Text:     p.Text,
		Seed:     seed,
		Output:   p.Output.Path,
		Stream:   p.Stream,
		Words:    true,
		CacheDir: cacheDir,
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

	var wres wireSynthesizeResult
	if err := json.Unmarshal(raw, &wres); err != nil {
		return res, &jobs.Error{Code: proto.CodeInternal, Message: "neutts result: " + err.Error()}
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
