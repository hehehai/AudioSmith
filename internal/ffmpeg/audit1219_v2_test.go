package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFFmpegHardeningDashHeadersAndEntrypoints(t *testing.T) {
	dir := t.TempDir()

	// 1. Leading hyphen paths rejected.
	for _, bad := range []string{"-", "-version", "-i", " -foo.mp4"} {
		if err := CheckMediaInput(bad); !errors.Is(err, ErrUnsafeInput) {
			t.Errorf("CheckMediaInput(%q) = %v, want ErrUnsafeInput", bad, err)
		}
	}

	// 2. Disguised DASH XML, SDP, and commented playlist past 128 bytes rejected.
	disguised := map[string]string{
		"dash.mp4":       `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011"></MPD>`,
		"sdp.wav":        "v=0\no=- 0 0 IN IP4 127.0.0.1\ns=Stream\n",
		"late_m3u.mp3":   strings.Repeat("# comment padding\n", 15) + "#EXTM3U\n#EXT-X-VERSION:3\nhttp://127.0.0.1/\n",
		"ffconcat.m4a":   strings.Repeat("# comment padding\n", 12) + "ffconcat version 1.0\nfile '/etc/passwd'\n",
		"pls_hidden.ogg": "\n\n[playlist]\nFile1=http://127.0.0.1/\n",
	}
	for name, content := range disguised {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := CheckMediaInput(p); !errors.Is(err, ErrUnsafeInput) {
			t.Errorf("CheckMediaInput(%s) = %v, want ErrUnsafeInput", name, err)
		}
	}

	// Valid binary WAV file is accepted (including a file whose basename starts with '-').
	validWAV := filepath.Join(dir, "-normal.wav")
	wavHead := append([]byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00"), make([]byte, 32)...)
	if err := os.WriteFile(validWAV, wavHead, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckMediaInput(validWAV); err != nil {
		t.Fatalf("CheckMediaInput(abs -normal.wav) = %v, want nil", err)
	}

	// 3. All Tool entrypoints reject unsafe inputs before invoking ffmpeg/ffprobe.
	badFile := filepath.Join(dir, "dash.mp4")
	tool := &Tool{FFmpeg: "/nonexistent/ffmpeg", FFprobe: "/nonexistent/ffprobe"}
	ctx := context.Background()

	if _, err := tool.Probe(ctx, "-bad.mp4"); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Probe(-bad.mp4) = %v, want ErrUnsafeInput", err)
	}
	if err := tool.EncodeAudio(ctx, EncodeOptions{Input: badFile, Output: filepath.Join(dir, "o.mp3"), Format: MP3}, nil); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("EncodeAudio(bad) = %v, want ErrUnsafeInput", err)
	}
	if err := tool.Transcode(ctx, TranscodeOptions{Input: badFile, Output: filepath.Join(dir, "o.mp4")}, nil); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Transcode(bad) = %v, want ErrUnsafeInput", err)
	}
	if _, err := tool.Thumbnails(ctx, badFile, []float64{0.1}, []string{filepath.Join(dir, "t.jpg")}, 120); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Thumbnails(bad) = %v, want ErrUnsafeInput", err)
	}
	if err := tool.Mux(ctx, MuxOptions{Video: badFile, Output: filepath.Join(dir, "m.mp4")}, nil); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Mux(bad video) = %v, want ErrUnsafeInput", err)
	}
	if err := tool.Mux(ctx, MuxOptions{Video: validWAV, Audio: []Track{{Path: badFile}}, Output: filepath.Join(dir, "m2.mp4")}, nil); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Mux(bad audio) = %v, want ErrUnsafeInput", err)
	}
	if err := tool.Burn(ctx, BurnOptions{Video: badFile, Output: filepath.Join(dir, "b.mp4")}, nil); !errors.Is(err, ErrUnsafeInput) {
		t.Errorf("Burn(bad) = %v, want ErrUnsafeInput", err)
	}

	// 4. Verify Tool.Probe passes "-i" immediately before the input path.
	argsFile := filepath.Join(dir, "ffprobe-args.txt")
	stub := filepath.Join(dir, "stub-ffprobe")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + argsFile + "\"\nprintf '{\"format\":{\"format_name\":\"wav\",\"duration\":\"1.0\"},\"streams\":[]}'\n"
	if err := os.WriteFile(stub, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	stubTool := &Tool{FFmpeg: stub, FFprobe: stub}
	if _, err := stubTool.Probe(ctx, validWAV); err != nil {
		t.Fatalf("stub Probe: %v", err)
	}
	rawArgs, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawArgs)), "\n")
	if len(lines) < 2 || lines[len(lines)-2] != "-i" || lines[len(lines)-1] != validWAV {
		t.Fatalf("ffprobe args tail = %v, want [..., -i, %s]", lines, validWAV)
	}
}
