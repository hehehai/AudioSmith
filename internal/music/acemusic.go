package music

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

const (
	maxACEJSONBytes = 16 << 20  // 16 MiB for ACE-Music JSON metadata/event responses
	maxACEWAVBytes  = 256 << 20 // 256 MiB for ACE-Music WAV downloads
)

// ACEMusicRunner connects to a locally running ACE-Music-V1-Flash HTTP
// service (default http://127.0.0.1:23765; docs/API.md).
type ACEMusicRunner struct {
	BaseURL      string
	AllowRemote  bool
	HTTP         *http.Client
	PollInterval time.Duration
}

var _ Runner = (*ACEMusicRunner)(nil)

// localHTTP uses Proxy: nil so local loopback calls bypass system proxies,
// blocks HTTP redirects so loopback validation cannot be bypassed via 3xx,
// and bounds header wait time with ResponseHeaderTimeout.
var localHTTP = &http.Client{
	Transport: &http.Transport{
		Proxy:                 nil,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       2 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func validACESessionID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, "/\\?#\r\n")
}

func (r *ACEMusicRunner) httpClient() *http.Client {
	if r.HTTP != nil {
		return r.HTTP
	}
	return localHTTP
}

func (r *ACEMusicRunner) pollInterval() time.Duration {
	if r.PollInterval > 0 {
		return r.PollInterval
	}
	return 500 * time.Millisecond
}

func (r *ACEMusicRunner) base() (string, error) {
	return ValidateLoopbackURL(r.BaseURL, r.AllowRemote)
}

// Health probes GET /api/identity and GET /api/info to check whether the
// ACE-Music-V1-Flash service is reachable and ready.
func (r *ACEMusicRunner) Health(ctx context.Context) (ACEMusicStatus, error) {
	base, err := r.base()
	if err != nil {
		return ACEMusicStatus{URL: r.BaseURL, Error: err.Error()}, err
	}
	st := ACEMusicStatus{URL: base}

	var ident struct {
		Service string `json:"service"`
		Version string `json:"version"`
	}
	if _, err := r.doJSON(ctx, base, http.MethodGet, "/api/identity", nil, &ident); err != nil {
		st.Error = err.Error()
		return st, err
	}
	if ident.Service != "" && ident.Service != "acemusic" {
		err := fmt.Errorf("unexpected service %q at %s", ident.Service, base)
		st.Error = err.Error()
		return st, err
	}
	st.Reachable = true
	st.Version = ident.Version

	var info struct {
		Readiness    string `json:"readiness"`
		Busy         bool   `json:"busy"`
		LMBackend    string `json:"lm_backend"`
		AudioBackend string `json:"audio_backend"`
	}
	if _, err := r.doJSON(ctx, base, http.MethodGet, "/api/info", nil, &info); err == nil {
		st.Readiness = info.Readiness
		st.Busy = info.Busy
		st.Backend = info.LMBackend
		if st.Backend == "" {
			st.Backend = info.AudioBackend
		}
		st.Ready = info.Readiness == "ready"
	} else {
		st.Ready = true
	}
	return st, nil
}

// Generate creates a session via POST /api/sessions, polls events until
// completion, downloads GET /api/sessions/{id}/wav, and writes req.OutPath.
func (r *ACEMusicRunner) Generate(ctx context.Context, req Request, onProgress func(Progress)) (Result, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return Result{}, fmt.Errorf("acemusic: prompt is required")
	}
	if req.OutPath == "" {
		return Result{}, fmt.Errorf("acemusic: outPath is required")
	}
	base, err := r.base()
	if err != nil {
		return Result{}, err
	}

	start := time.Now()
	emit := func(p Progress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	body := map[string]any{
		"caption":   req.Prompt,
		"streaming": true,
	}
	if req.Instrumental {
		body["lyrics"] = ""
	} else if req.Lyrics != "" {
		body["lyrics"] = req.Lyrics
	}
	if req.Duration > 0 {
		body["duration"] = req.Duration
	}
	if req.Seed != nil {
		body["seed"] = *req.Seed
	}
	if req.BPM > 0 {
		body["bpm"] = req.BPM
	}
	if req.Key != "" {
		body["keyscale"] = req.Key
	}
	if req.TimeSignature != "" {
		if beats, err := parseBeats(req.TimeSignature); err == nil && beats > 0 {
			body["timesignature"] = beats
		}
	}
	if req.Steps > 0 {
		body["steps"] = req.Steps
	}
	if req.Guidance > 0 {
		body["cfg_scale"] = req.Guidance
	}
	if req.ScoreABC != "" {
		body["score"] = req.ScoreABC
	}

	emit(Progress{Stage: "loading", Fraction: 0.02, Message: "Starting ACE Music session"})

	var created struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Options struct {
			Seed     *int64  `json:"seed"`
			Duration float64 `json:"duration"`
		} `json:"options"`
	}
	if _, err := r.doJSON(ctx, base, http.MethodPost, "/api/sessions", body, &created); err != nil {
		return Result{}, fmt.Errorf("acemusic create session: %w", err)
	}
	if !validACESessionID(created.ID) {
		return Result{}, fmt.Errorf("acemusic create session: invalid session id %q", created.ID)
	}
	escID := url.PathEscape(created.ID)

	var (
		seen      int
		resSeed   = created.Options.Seed
		resBPM    = req.BPM
		resKey    = req.Key
		resABC    = req.ScoreABC
		targetDur = req.Duration
		audioSec  float64
		lastErr   string
	)
	if targetDur <= 0 && created.Options.Duration > 0 {
		targetDur = created.Options.Duration
	}

	// Poll events until terminal status.
	for {
		var page struct {
			Status string `json:"status"`
			Events []struct {
				Seq      int    `json:"seq"`
				Event    string `json:"event"`
				Stage    string `json:"stage"`
				Status   string `json:"status"`
				Seed     *int64 `json:"seed"`
				End      int64  `json:"end"`
				SR       int    `json:"sample_rate"`
				Text     string `json:"text"`
				Message  string `json:"message"`
				Metadata *struct {
					BPM      int     `json:"bpm"`
					KeyScale string  `json:"keyscale"`
					Duration float64 `json:"duration"`
				} `json:"metadata"`
			} `json:"events"`
		}
		path := "/api/sessions/" + escID + "/events?since=" + strconv.Itoa(seen)
		if _, err := r.doJSON(ctx, base, http.MethodGet, path, nil, &page); err != nil {
			if ctx.Err() != nil {
				r.stopBestEffort(base, escID)
				return Result{}, ctx.Err()
			}
			return Result{}, fmt.Errorf("acemusic poll events: %w", err)
		}

		for _, ev := range page.Events {
			if ev.Seq > seen {
				seen = ev.Seq
			}
			switch ev.Event {
			case "status":
				if ev.Seed != nil && resSeed == nil {
					s := *ev.Seed
					resSeed = &s
				}
			case "metadata":
				if ev.Metadata != nil {
					if ev.Metadata.BPM > 0 {
						resBPM = ev.Metadata.BPM
					}
					if ev.Metadata.KeyScale != "" {
						resKey = ev.Metadata.KeyScale
					}
					if ev.Metadata.Duration > 0 {
						targetDur = ev.Metadata.Duration
					}
				}
			case "abc", "abc_final":
				if ev.Text != "" {
					resABC = ev.Text
				}
			case "lm_progress":
				emit(Progress{Stage: "planning", Fraction: 0.2, Message: "Planning " + ev.Stage})
			case "dit":
				frac := 0.5
				if targetDur > 0 && ev.End > 0 {
					frac = min(0.85, 0.25+0.6*(float64(ev.End)/25.0)/targetDur)
				}
				emit(Progress{Stage: "rendering", Fraction: frac, AudioSeconds: audioSec, Message: "Rendering audio"})
			case "decoder", "audio":
				sr := ev.SR
				if sr <= 0 {
					sr = 48000
				}
				if ev.End > 0 {
					audioSec = float64(ev.End) / float64(sr)
				}
				frac := 0.75
				if targetDur > 0 && audioSec > 0 {
					frac = min(0.95, 0.3+0.65*(audioSec/targetDur))
				}
				emit(Progress{Stage: "decoding", Fraction: frac, AudioSeconds: audioSec, Message: "Decoding audio"})
			case "error":
				if ev.Message != "" {
					lastErr = ev.Message
				}
			}
		}

		switch page.Status {
		case "complete":
			goto download
		case "failed":
			if lastErr == "" {
				lastErr = "generation failed"
			}
			return Result{}, fmt.Errorf("acemusic: %s", lastErr)
		case "stopped", "paused":
			return Result{}, fmt.Errorf("acemusic: session %s before completion", page.Status)
		}

		select {
		case <-ctx.Done():
			r.stopBestEffort(base, escID)
			return Result{}, ctx.Err()
		case <-time.After(r.pollInterval()):
		}
	}

download:
	emit(Progress{Stage: "finalizing", Fraction: 0.96, AudioSeconds: audioSec, Message: "Downloading WAV"})
	wavData, err := r.doLimit(ctx, base, http.MethodGet, "/api/sessions/"+escID+"/wav", nil, nil, maxACEWAVBytes)
	if err != nil {
		return Result{}, fmt.Errorf("acemusic download wav: %w", err)
	}
	wr, err := wav.NewReader(bytes.NewReader(wavData))
	if err != nil {
		return Result{}, fmt.Errorf("acemusic invalid wav: %w", err)
	}
	fm := wr.Format()
	if fm.Rate <= 0 || fm.Channels <= 0 || wr.Frames() <= 0 {
		return Result{}, fmt.Errorf("acemusic invalid wav: empty or malformed audio")
	}
	sr, ch, dur := fm.Rate, fm.Channels, float64(wr.Frames())/float64(fm.Rate)
	if err := writeFileAtomic(req.OutPath, wavData); err != nil {
		return Result{}, fmt.Errorf("acemusic write wav: %w", err)
	}

	res := Result{
		OutPath:    req.OutPath,
		SampleRate: sr,
		Channels:   ch,
		Duration:   dur,
		Seed:       resSeed,
		BPM:        resBPM,
		Key:        resKey,
		ScoreABC:   resABC,
		GenSeconds: time.Since(start).Seconds(),
	}
	emit(Progress{Stage: "finalizing", Fraction: 1.0, AudioSeconds: res.Duration, Message: "Done"})
	return res, nil
}

func (r *ACEMusicRunner) stopBestEffort(base, escID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = r.doJSON(ctx, base, http.MethodPost, "/api/sessions/"+escID+"/stop", map[string]any{}, nil)
}

func (r *ACEMusicRunner) doJSON(ctx context.Context, base, method, path string, body any, out any) ([]byte, error) {
	return r.doLimit(ctx, base, method, path, body, out, maxACEJSONBytes)
}

func (r *ACEMusicRunner) doLimit(ctx context.Context, base, method, path string, body any, out any, limit int64) ([]byte, error) {
	var raw []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	var rd io.Reader
	if raw != nil {
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return nil, err
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.httpClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %v", ErrServiceOffline, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s: response exceeded %d bytes", path, limit)
	}
	if resp.StatusCode/100 != 2 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 256 {
			msg = msg[:256] + "…"
		}
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	return data, nil
}

func parseBeats(ts string) (int, error) {
	parts := strings.SplitN(strings.TrimSpace(ts), "/", 2)
	return strconv.Atoi(strings.TrimSpace(parts[0]))
}
