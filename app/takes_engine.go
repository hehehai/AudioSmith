package main

// The engine's executors as the library's renders ask for them: each
// chunk's tts.synthesize (useEngine), and the other gpu methods of
// renders that check what they made (useEngineFor: story lead-ins align
// and transcribe); split from takes.go.

import (
	"context"
	"encoding/json"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/jobs"
)

// useEngine gives renders the engine's tts.synthesize executor; fn is
// asked as each render starts (the engine may connect later).
func (l *library) useEngine(fn func() jobs.Executor) {
	l.synthMu.Lock()
	l.synth = fn
	l.synthMu.Unlock()
}

// useEngineFor gives renders the engine's executors of other gpu methods
// (stt.align, stt.transcribe: story lead-ins).
func (l *library) useEngineFor(fn func(method string) jobs.Executor) {
	l.synthMu.Lock()
	l.engineFn = fn
	l.synthMu.Unlock()
}

func (l *library) engineExecutor(method string) jobs.Executor {
	l.synthMu.Lock()
	fn := l.engineFn
	l.synthMu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(method)
}

// modelRepo is the repo of a catalogue entry ("" when it has none).
func modelRepo(id string) string {
	e, _ := catalog.Builtin().ByID(id)
	return e.Repo
}

func (l *library) synthExecutor() jobs.Executor {
	l.synthMu.Lock()
	fn := l.synth
	l.synthMu.Unlock()
	var eng jobs.Executor
	if fn != nil {
		eng = fn()
	}
	var outside, local jobs.Executor
	if l.vv != nil {
		outside = l.vv.Executor()
	}
	if l.neutts != nil {
		local = l.neutts.Executor()
	}
	if outside == nil && local == nil {
		return eng
	}
	return synthRouter(eng, outside, local)
}

// synthRouter dispatches tts.synthesize jobs to the NeuTTS Mini helper when
// the model family is neutts_mini (requiring neither the Swift MLX engine nor
// GPU memory), to external character engines (VOICEVOX / AivisSpeech) when
// IsExternal, and otherwise to the app's MLX engine.
func synthRouter(eng, outside, local jobs.Executor) jobs.Executor {
	return jobs.ExecutorFunc(func(ctx context.Context, job jobs.Job, report func(jobs.Progress), chunk func(json.RawMessage)) (json.RawMessage, error) {
		var head struct {
			Model string `json:"model"`
		}
		json.Unmarshal(job.Params, &head)
		if head.Model != "" {
			e := entryFor(head.Model)
			if e.Family == "neutts_mini" && local != nil {
				return local.Run(ctx, job, report, chunk)
			}
			if e.IsExternal() && outside != nil {
				return outside.Run(ctx, job, report, chunk)
			}
		}
		if eng == nil {
			return nil, &jobs.Error{Code: "engine_unavailable", Message: "The engine is not connected.", Retryable: true}
		}
		return eng.Run(ctx, job, report, chunk)
	})
}

// errNeuttsUnavailable indicates the NeuTTS Mini helper binary is missing.
type errNeuttsUnavailable struct{}

func (errNeuttsUnavailable) Error() string {
	return i18n.T("The lightweight multilingual speech runtime is not bundled in this build. Reinstall AudioSmith or build the NeuTTS helper.")
}

// auxSnapshots are the snapshot directories of the auxiliary repos of a
// model (engine.ExecutorOptions.AuxPaths).
func (l *library) auxSnapshots(ctx context.Context, repo string) map[string]string {
	return hub.AuxSnapshotsIn(modelCaches(l.settings.Get()), entryFor(repo))
}

// modelReady is services.Config.Ready: the model is downloaded, or its
// outside engine answers (voicevox_app.go). For neutts_mini it also verifies
// the standalone audiosmith-neutts helper binary is available.
func (l *library) modelReady(ctx context.Context, repo string) error {
	e := entryFor(repo)
	if e.IsExternal() {
		return l.characterEngineReady(ctx)
	}
	if _, err := l.modelSnapshot(ctx, repo); err != nil {
		return err
	}
	if e.Family == "neutts_mini" {
		if l.neutts == nil || !l.neutts.Available() {
			return errNeuttsUnavailable{}
		}
	}
	return nil
}
