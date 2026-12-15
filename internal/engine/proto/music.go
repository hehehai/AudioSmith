package proto

// Music generation (docs/protocol-v2.md §5.7, thread #190): music.generate
// renders a 48 kHz stereo song or instrumental track from a style prompt
// and optional lyrics. Streaming backends may emit music.chunk notifications
// while generating.
// The Swift mirror is engine/Sources/AudioSmithProtocol/WireMusic.swift.

const (
	MethodMusicGenerate = "music.generate" // request, job (music)
	MethodMusicChunk    = "music.chunk"    // notification, engine → app: streamed audio window
)

// MusicGenerateParams are music.generate's params.
type MusicGenerateParams struct {
	Model         string  `json:"model"`
	ModelPath     string  `json:"modelPath,omitempty"`
	Prompt        string  `json:"prompt"`
	Lyrics        string  `json:"lyrics,omitempty"`
	Instrumental  bool    `json:"instrumental,omitempty"`
	Language      string  `json:"language,omitempty"`
	Duration      float64 `json:"duration,omitempty"` // target seconds; 0 = model decides
	BPM           int     `json:"bpm,omitempty"`
	Key           string  `json:"key,omitempty"`           // e.g. "C major", "A minor"
	TimeSignature string  `json:"timeSignature,omitempty"` // e.g. "4/4", "3/4"
	Seed          *int64  `json:"seed,omitempty"`
	Steps         int     `json:"steps,omitempty"`
	Guidance      float64 `json:"guidance,omitempty"`
	ScoreABC      string  `json:"scoreABC,omitempty"`
	Stream        bool    `json:"stream,omitempty"`
	OutPath       string  `json:"outPath"`
}

// MusicGenerateResult is music.generate's result.
type MusicGenerateResult struct {
	OutPath    string  `json:"outPath"`
	SampleRate int     `json:"sampleRate"`
	Channels   int     `json:"channels"`
	Duration   float64 `json:"duration"`
	Seed       *int64  `json:"seed,omitempty"`
	BPM        int     `json:"bpm,omitempty"`
	Key        string  `json:"key,omitempty"`
	ScoreABC   string  `json:"scoreABC,omitempty"`
	GenSeconds float64 `json:"genSeconds"`
}

// MusicChunk is music.chunk's params: one streamed audio window from a
// music generation job. Either PCMPath (a file written by the worker) or
// Data (base64 PCM) is set.
type MusicChunk struct {
	Job        string `json:"job"`
	Seq        int    `json:"seq"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
	PCMPath    string `json:"pcmPath,omitempty"`
	Data       []byte `json:"data,omitempty"`
	Final      bool   `json:"final,omitempty"`
}
