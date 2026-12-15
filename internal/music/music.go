// Package music implements local music generation backends for AudioSmith:
//   - AceStepRunner: native C++/GGML acestep.cpp CLI (ace-lm + ace-synth)
//   - ACEMusicRunner: local HTTP connector to ACE-Music-V1-Flash (127.0.0.1:23765)
//
// Imports: dsp/wav (reading generated WAV metadata).
package music

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

// DefaultACEMusicURL is the default local address of the ACE-Music-V1-Flash
// background service (docs/API.md).
const DefaultACEMusicURL = "http://127.0.0.1:23765"

// ErrBinariesMissing is returned when the native acestep.cpp binaries
// (ace-lm, ace-synth) cannot be found.
var ErrBinariesMissing = errors.New("acestep.cpp binaries (ace-lm, ace-synth) not installed")

// ErrServiceOffline is returned when the external ACE-Music HTTP service
// is not reachable.
var ErrServiceOffline = errors.New("ACE Music local service is not running")

// ErrRemoteURLNotAllowed is returned when a non-loopback URL is given
// without AllowRemote.
var ErrRemoteURLNotAllowed = errors.New("music service URL must be a loopback address (127.0.0.1 or localhost)")

// Runner generates a music track to req.OutPath (48 kHz stereo WAV).
type Runner interface {
	Generate(ctx context.Context, req Request, onProgress func(Progress)) (Result, error)
}

// Request describes a music generation job.
type Request struct {
	Model         string
	ModelPath     string
	Prompt        string
	Lyrics        string
	Instrumental  bool
	Language      string
	Duration      float64 // target seconds; 0 = model decides
	BPM           int
	Key           string // e.g. "C major", "A minor"
	TimeSignature string // e.g. "4/4", "3/4"
	Seed          *int64
	Steps         int
	Guidance      float64
	ScoreABC      string
	Stream        bool
	OutPath       string
}

// Result describes a finished music track.
type Result struct {
	OutPath    string
	SampleRate int
	Channels   int
	Duration   float64
	Seed       *int64
	BPM        int
	Key        string
	ScoreABC   string
	GenSeconds float64
}

// Progress reports incremental generation progress.
type Progress struct {
	Stage        string  // "loading", "planning", "rendering", "decoding", "finalizing"
	Fraction     float64 // 0..1, or < 0 when indeterminate
	AudioSeconds float64
	Message      string
}

// ACEMusicStatus describes the health of a local ACE-Music-V1-Flash server.
type ACEMusicStatus struct {
	URL       string `json:"url"`
	Reachable bool   `json:"reachable"`
	Ready     bool   `json:"ready"`
	Version   string `json:"version,omitempty"`
	Readiness string `json:"readiness,omitempty"`
	Backend   string `json:"backend,omitempty"`
	Busy      bool   `json:"busy,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ValidateLoopbackURL checks that raw is a valid http(s) URL pointing to
// localhost / 127.0.0.1 / ::1 (unless allowRemote is true).
func ValidateLoopbackURL(raw string, allowRemote bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = DefaultACEMusicURL
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid music service URL %q", raw)
	}
	if !allowRemote {
		host := strings.ToLower(u.Hostname())
		if host != "localhost" {
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsLoopback() {
				return "", fmt.Errorf("%w: %s", ErrRemoteURLNotAllowed, raw)
			}
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// writeFileAtomic writes data to dst via a temporary sibling file and rename.
func writeFileAtomic(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".music-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		os.Remove(tmpName)
		return err
	}
	return nil
}

// probeWAV reads a WAV file's sample rate, channel count and duration.
func probeWAV(path string) (sampleRate, channels int, duration float64, err error) {
	f, err := wav.Open(path)
	if err != nil {
		return 0, 0, 0, err
	}
	defer f.Close()
	fm := f.Format()
	return fm.Rate, fm.Channels, f.Seconds(), nil
}
