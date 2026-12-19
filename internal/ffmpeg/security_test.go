package ffmpeg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestWithProtocolWhitelistOrder(t *testing.T) {
	got := withProtocolWhitelist([]string{"-ss", "1.0", "-i", "a.wav", "-f", "concat", "-safe", "0", "-i", "list.txt", "-c:a", "pcm_s16le"})
	want := []string{"-ss", "1.0", "-protocol_whitelist", "file,pipe", "-i", "a.wav", "-f", "concat", "-safe", "0", "-protocol_whitelist", "file,pipe", "-i", "list.txt", "-c:a", "pcm_s16le"}
	if !slices.Equal(got, want) {
		t.Fatalf("withProtocolWhitelist = %v, want %v", got, want)
	}
	// Already whitelisted input is not duplicated.
	got2 := withProtocolWhitelist([]string{"-protocol_whitelist", "file,pipe", "-i", "a.wav"})
	if !slices.Equal(got2, []string{"-protocol_whitelist", "file,pipe", "-i", "a.wav"}) {
		t.Fatalf("duplicate whitelist: %v", got2)
	}
}

func TestCheckMediaInputRejectsPlaylistsAndProtocols(t *testing.T) {
	dir := t.TempDir()

	// 1. Dangerous extensions
	for _, ext := range []string{".m3u8", ".M3U", ".pls", ".mpd", ".concat", ".ffconcat", ".asx", ".xspf", ".sdp"} {
		p := filepath.Join(dir, "evil"+ext)
		if err := os.WriteFile(p, []byte("plain"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CheckMediaInput(p); !errors.Is(err, ErrUnsafeInput) {
			t.Errorf("CheckMediaInput(%s) = %v, want ErrUnsafeInput", ext, err)
		}
	}

	// 2. Playlist magic disguised with allowed media extension (.mp3, .bin)
	for name, body := range map[string]string{
		"disguised.mp3":     "#EXTM3U\n#EXTINF:10,\nfile:///etc/passwd\n",
		"bom_disguised.bin": "\xEF\xBB\xBF#EXTM3U\n#EXT-X-VERSION:3\n",
		"concat.wav":        "ffconcat version 1.0\nfile '/tmp/secret.wav'\n",
		"pls.ogg":           "[playlist]\nFile1=http://127.0.0.1:3901/v1/takes\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := CheckMediaInput(p); !errors.Is(err, ErrUnsafeInput) {
			t.Errorf("CheckMediaInput(%s) = %v, want ErrUnsafeInput", name, err)
		}
	}

	// 3. URL / protocol prefixes
	for _, bad := range []string{
		"http://127.0.0.1:3901/health",
		"https://example.com/a.mp3",
		"file:///Users/victim/secret.wav",
		"concat:/tmp/a.wav|/tmp/b.wav",
		"subfile,,start,0,end,100,,:/tmp/a.wav",
	} {
		if err := CheckMediaInput(bad); !errors.Is(err, ErrUnsafeInput) {
			t.Errorf("CheckMediaInput(%q) = %v, want ErrUnsafeInput", bad, err)
		}
	}

	// 4. Legitimate local media file passes
	good := filepath.Join(dir, "normal.wav")
	if err := os.WriteFile(good, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CheckMediaInput(good); err != nil {
		t.Errorf("CheckMediaInput(valid wav) = %v", err)
	}
}

func TestProbeAndDecodePassProtocolWhitelistBeforeInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "clip.wav")
	if err := os.WriteFile(in, []byte("RIFF\x24\x00\x00\x00WAVEfmt "), 0o644); err != nil {
		t.Fatal(err)
	}

	probeArgsFile := filepath.Join(dir, "probe.args")
	fakeProbe := filepath.Join(dir, "ffprobe")
	probeScript := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + probeArgsFile + "\necho '{\"format\":{\"format_name\":\"wav\",\"duration\":\"1.0\"},\"streams\":[{\"codec_type\":\"audio\",\"codec_name\":\"pcm_s16le\",\"sample_rate\":\"24000\",\"channels\":1}]}'\n"
	if err := os.WriteFile(fakeProbe, []byte(probeScript), 0o755); err != nil {
		t.Fatal(err)
	}

	ffArgsFile := filepath.Join(dir, "ffmpeg.args")
	fakeFF := filepath.Join(dir, "ffmpeg")
	ffScript := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + ffArgsFile + "\nfor a; do last=$a; done\nprintf 'RIFF' > \"$last\"\n"
	if err := os.WriteFile(fakeFF, []byte(ffScript), 0o755); err != nil {
		t.Fatal(err)
	}

	tool := &Tool{FFmpeg: fakeFF, FFprobe: fakeProbe}
	if _, err := tool.Probe(context.Background(), in); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	pArgs := strings.Split(strings.TrimSpace(mustReadFile(t, probeArgsFile)), "\n")
	wlIdx := slices.Index(pArgs, "-protocol_whitelist")
	inIdx := slices.Index(pArgs, in)
	if wlIdx < 0 || wlIdx+1 >= len(pArgs) || pArgs[wlIdx+1] != "file,pipe" || wlIdx > inIdx {
		t.Fatalf("ffprobe args missing -protocol_whitelist file,pipe before input: %v", pArgs)
	}

	out := filepath.Join(dir, "out.wav")
	if err := tool.DecodeAudio(context.Background(), DecodeOptions{Input: in, Output: out}, nil); err != nil {
		t.Fatalf("DecodeAudio: %v", err)
	}
	fArgs := strings.Split(strings.TrimSpace(mustReadFile(t, ffArgsFile)), "\n")
	wlIdx = slices.Index(fArgs, "-protocol_whitelist")
	iIdx := slices.Index(fArgs, "-i")
	if wlIdx < 0 || wlIdx+1 >= len(fArgs) || fArgs[wlIdx+1] != "file,pipe" || wlIdx > iIdx {
		t.Fatalf("ffmpeg DecodeAudio args missing -protocol_whitelist file,pipe before -i: %v", fArgs)
	}

	// Probe rejects HLS container reported by ffprobe even if extension/magic bypassed.
	hlsProbe := filepath.Join(dir, "ffprobe-hls")
	if err := os.WriteFile(hlsProbe, []byte("#!/bin/sh\necho '{\"format\":{\"format_name\":\"hls,applehttp\",\"duration\":\"1.0\"},\"streams\":[]}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Tool{FFmpeg: fakeFF, FFprobe: hlsProbe}).Probe(context.Background(), in); !errors.Is(err, ErrUnsafeInput) {
		t.Fatalf("Probe(hls container) = %v, want ErrUnsafeInput", err)
	}
}

func TestBurnSubtitleExtensionAllowlist(t *testing.T) {
	dir := t.TempDir()
	vid := filepath.Join(dir, "v.mp4")
	out := filepath.Join(dir, "out.mp4")
	if err := os.WriteFile(vid, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := &Tool{
		FFmpeg:  "/nonexistent-ffmpeg",
		filters: map[string]bool{"subtitles": true},
	}
	for _, badName := range []string{
		"inject.srt:original_size=1x1,crop=10:10",
		"evil.srt,drawbox=0:0:10:10",
		"notes.txt",
		"noext",
	} {
		sub := filepath.Join(dir, badName)
		if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:01,000\nhi\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := tool.Burn(context.Background(), BurnOptions{Video: vid, Subtitles: sub, Output: out}, nil)
		if err == nil || !strings.Contains(err.Error(), "unsupported subtitle extension") {
			t.Errorf("Burn(%q) = %v, want unsupported subtitle extension error", badName, err)
		}
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
