package ffmpeg

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// localProtocolWhitelist restricts ffmpeg/ffprobe inputs to local files and pipes,
// blocking SSRF and external-reference protocols (http, https, concat, subfile, etc.).
const localProtocolWhitelist = "file,pipe"

// ErrUnsafeInput is returned when a media path names a playlist, external-reference
// demuxer, or non-local protocol.
var ErrUnsafeInput = errors.New("ffmpeg: unsafe media input")

var unsafeMediaExts = map[string]bool{
	".m3u8": true, ".m3u": true, ".pls": true, ".mpd": true,
	".concat": true, ".ffconcat": true, ".asx": true, ".xspf": true,
	".sdp": true, ".ram": true, ".strm": true,
}

var unsafeProtocolPrefixes = []string{
	"concat:", "subfile:", "subfile,", "crypto:", "data:", "cache:", "tee:", "pipe:", "fd:", "file:", "async:",
}

var unsafeProbeFormats = map[string]bool{
	"hls": true, "applehttp": true, "concat": true, "dash": true,
	"sdp": true, "rtp": true, "rtsp": true, "subfile": true,
}

// CheckMediaInput rejects playlist/external-reference file extensions, URL/protocol
// prefixes, option-like leading hyphens, and playlist/DASH/SDP magic headers
// (even when disguised with a media extension).
func CheckMediaInput(path string) error {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return fmt.Errorf("%w: empty input path", ErrUnsafeInput)
	}
	if strings.HasPrefix(trimmed, "-") {
		return fmt.Errorf("%w: input path must not start with '-'", ErrUnsafeInput)
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "://") {
		return fmt.Errorf("%w: protocol URLs are not allowed", ErrUnsafeInput)
	}
	for _, pfx := range unsafeProtocolPrefixes {
		if strings.HasPrefix(lower, pfx) {
			return fmt.Errorf("%w: protocol %q is not allowed", ErrUnsafeInput, strings.TrimRight(pfx, ":,"))
		}
	}
	ext := strings.ToLower(filepath.Ext(trimmed))
	if unsafeMediaExts[ext] {
		return fmt.Errorf("%w: playlist or external-reference format %q is not allowed", ErrUnsafeInput, ext)
	}
	if f, err := os.Open(trimmed); err == nil {
		var buf [4 << 10]byte
		n, _ := f.Read(buf[:])
		f.Close()
		if err := checkMediaHeader(buf[:n]); err != nil {
			return err
		}
	}
	return nil
}

func checkMediaHeader(raw []byte) error {
	head := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	headStr := strings.ToLower(strings.TrimSpace(string(head)))
	for _, magic := range []string{"#extm3u", "#ext-x-", "ffconcat version", "[playlist]"} {
		if strings.HasPrefix(headStr, magic) {
			return fmt.Errorf("%w: playlist content is not allowed", ErrUnsafeInput)
		}
	}
	// Only inspect deeper text markers when the probe window looks textual
	// (no NUL bytes), preventing false positives on binary media containers.
	if bytes.IndexByte(head, 0) >= 0 {
		return nil
	}
	if strings.HasPrefix(headStr, "v=0\n") || strings.HasPrefix(headStr, "v=0\r\n") {
		return fmt.Errorf("%w: SDP content is not allowed", ErrUnsafeInput)
	}
	if strings.Contains(headStr, "<mpd") || strings.Contains(headStr, "<asx") || strings.Contains(headStr, "<playlist") {
		return fmt.Errorf("%w: playlist/DASH XML content is not allowed", ErrUnsafeInput)
	}
	for _, line := range strings.Split(headStr, "\n") {
		lt := strings.TrimSpace(line)
		for _, magic := range []string{"#extm3u", "#ext-x-", "ffconcat version", "[playlist]"} {
			if strings.HasPrefix(lt, magic) {
				return fmt.Errorf("%w: playlist content is not allowed", ErrUnsafeInput)
			}
		}
	}
	return nil
}

func isUnsafeProbeFormat(format string) bool {
	for _, part := range strings.Split(strings.ToLower(format), ",") {
		if unsafeProbeFormats[strings.TrimSpace(part)] {
			return true
		}
	}
	return false
}

// withProtocolWhitelist ensures every "-i" input option is preceded by
// "-protocol_whitelist file,pipe".
func withProtocolWhitelist(args []string) []string {
	out := make([]string, 0, len(args)+4)
	hasWhitelistForNext := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-protocol_whitelist" {
			hasWhitelistForNext = true
			out = append(out, a)
			continue
		}
		if a == "-i" {
			if !hasWhitelistForNext {
				out = append(out, "-protocol_whitelist", localProtocolWhitelist)
			}
			hasWhitelistForNext = false
			out = append(out, a)
			continue
		}
		out = append(out, a)
	}
	return out
}

// run runs ffmpeg with args (inputs, filters, codecs: not the output),
// writing out through a temporary file beside it that is renamed when
// ffmpeg succeeds (a failure or a cancel removes it). duration (seconds,
// 0 = unknown) turns ffmpeg's progress into fractions for progress.
func (t *Tool) run(ctx context.Context, args []string, out string, duration float64, progress func(float64)) error {
	return t.runIn(ctx, "", args, out, duration, progress)
}

// runIn is run in the working directory dir ("" = the app's).
func (t *Tool) runIn(ctx context.Context, dir string, args []string, out string, duration float64, progress func(float64)) error {
	if t == nil || t.FFmpeg == "" {
		return ErrNotFound
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	tmp, err := partFile(out)
	if err != nil {
		return err
	}
	full := append([]string{"-hide_banner", "-nostdin", "-y", "-loglevel", "error", "-nostats", "-progress", "pipe:1"}, withProtocolWhitelist(args)...)
	full = append(full, tmp)
	cmd := command(ctx, t.FFmpeg, full...)
	cmd.Dir = dir
	var errb tailBuffer
	cmd.Stderr = &errb
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		os.Remove(tmp) // code review 1103 L2: no empty .part left behind
		return err
	}
	if err := cmd.Start(); err != nil {
		os.Remove(tmp)
		return &RunError{Err: err}
	}
	readProgress(stdout, duration, progress) // until ffmpeg closes it
	err = cmd.Wait()
	if err != nil {
		os.Remove(tmp)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &RunError{Err: err, Tail: lastLine(errb.String())}
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		os.Remove(tmp)
		return err
	}
	if progress != nil {
		progress(1)
	}
	return nil
}

// partFile creates the empty temporary file ffmpeg writes out to: beside
// it, hidden, with out's extension (ffmpeg picks the format by it) and a
// random part, created exclusively (code review 11-02, N2: a predictable
// name in a shared folder could be a symlink planted there, which ffmpeg
// -y would follow). ffmpeg overwrites this file of ours.
func partFile(out string) (string, error) {
	ext := filepath.Ext(out)
	f, err := os.CreateTemp(filepath.Dir(out), "."+strings.TrimSuffix(filepath.Base(out), ext)+".*.part"+ext)
	if err != nil {
		return "", err
	}
	f.Close()
	return f.Name(), nil
}

// readProgress follows `-progress pipe:1`: key=value lines, a block per
// update, out_time_us the position written.
func readProgress(r io.Reader, duration float64, progress func(float64)) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || progress == nil || duration <= 0 {
			continue
		}
		switch k {
		case "out_time_us", "out_time_ms": // both are microseconds
			us, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			if err == nil && us > 0 {
				progress(min(float64(us)/1e6/duration, 0.999))
			}
		}
	}
	io.Copy(io.Discard, r)
}

// tailBuffer keeps the last 8 KB written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if n := b.buf.Len(); n > 8<<10 {
		rest := b.buf.Bytes()[n-(8<<10):]
		b.buf = *bytes.NewBuffer(append([]byte(nil), rest...))
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// secs formats seconds for ffmpeg's -ss / -t.
func secs(s float64) string { return strconv.FormatFloat(s, 'f', 3, 64) }
