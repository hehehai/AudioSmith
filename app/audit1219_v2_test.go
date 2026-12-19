package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/ffmpeg"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/telephony"
)

func TestSettingsNetworkMalformedURLNoPanic(t *testing.T) {
	// Direct reach() with malformed URL returns netCheck{ok: false, err: ...} instead of panicking.
	res := reach(http.DefaultClient, "http://[::1")
	if res.ok || res.err == "" {
		t.Fatalf("reach(malformed) = %+v, want ok=false with error", res)
	}

	// testNetwork with a malformed endpoint must complete without panicking.
	a, _, _ := newTestApp(t)
	a.prefs.Models.Endpoints = []string{"http://[::1"}
	done := make(chan []netCheck, 1)
	savedReach := reach
	reach = func(c *http.Client, host string) netCheck {
		if host == "http://[::1" {
			return savedReach(c, host)
		}
		return netCheck{host: host, ok: true}
	}
	t.Cleanup(func() { reach = savedReach })
	a.testNetwork(func(checks []netCheck) {
		done <- checks
	})
	checks := <-done
	found := false
	for _, ch := range checks {
		if ch.host == "http://[::1" {
			found = true
			if ch.ok || ch.err == "" {
				t.Fatalf("malformed endpoint check = %+v, want ok=false with err", ch)
			}
		}
	}
	if !found {
		t.Fatalf("malformed endpoint missing from results: %+v", checks)
	}
}

func TestTwilioCheckTunnelMalformedURLNoPanic(t *testing.T) {
	a, _, _ := newTestApp(t)
	a.callGW = telephony.NewGateway(func() telephony.GatewayConfig { return telephony.GatewayConfig{} }, nil, t.Logf)
	a.prefs.Calls.Enabled = true
	a.callGWAddr = "127.0.0.1:3950"
	a.prefs.Calls.PublicURL = "https://[::1"

	a.checkTunnel()
	if a.tw.tunnel != "fail" || a.tw.tunnelMsg == "" {
		t.Fatalf("checkTunnel(malformed) = (%q, %q), want fail with message", a.tw.tunnel, a.tw.tunnelMsg)
	}
}

func TestIntegrationsSaveSnippetAtomicAndMode0600(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "config.json")
	content := `{"api_key":"secret-token-123"}`
	if err := saveSnippet(dst, content); err != nil {
		t.Fatalf("saveSnippet: %v", err)
	}
	fi, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("saveSnippet perm = %#o, want 0600", perm)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != content {
		t.Fatalf("content = (%q, %v), want %q", string(got), err, content)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover temp file %q", e.Name())
		}
	}
}

func TestSettingsGeneralDualIconHiddenNoteWithAPIEnabled(t *testing.T) {
	a, _, _ := newTestApp(t)
	tt := ui.NewTester(a.view, 1100, 1400)
	a.navigate("/settings/general")

	// HideMenuBar + HideDock + CloseToTray=false + API.Enabled=true -> must show hidden note.
	a.updateSettings(func(s *settings.Settings) {
		s.General.HideMenuBar = true
		s.General.HideDock = true
		s.General.CloseToTray = false
		s.API.Enabled = true
	})
	tt.Frame()
	if !tt.HasText("Both icons are hidden.") {
		t.Fatalf("expected dual-icon hidden note when API.Enabled=true, got texts: %q", tt.Texts())
	}

	// Turning API.Enabled=false (with CloseToTray=false and no active work/agents) hides the note.
	a.updateSettings(func(s *settings.Settings) {
		s.API.Enabled = false
	})
	tt.Frame()
	if tt.HasText("Both icons are hidden.") {
		t.Fatalf("unexpected dual-icon hidden note when neither CloseToTray nor API.Enabled is on")
	}
}

func TestDubFFTranscodeAndThumbnailRejectUnsafeInput(t *testing.T) {
	dir := t.TempDir()
	playlist := filepath.Join(dir, "fake.mp4")
	if err := os.WriteFile(playlist, []byte("#EXTM3U\n#EXT-X-VERSION:3\nhttp://127.0.0.1/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := &ffmpeg.Tool{FFmpeg: "/nonexistent/ffmpeg", FFprobe: "/nonexistent/ffprobe"}

	if _, err := ffTranscode(context.Background(), tool, "j1", proto.TranscodeParams{
		Input:  playlist,
		Output: proto.Output{Path: filepath.Join(dir, "out.mp4")},
	}, nil); !errors.Is(err, ffmpeg.ErrUnsafeInput) {
		t.Fatalf("ffTranscode(playlist) = %v, want ErrUnsafeInput", err)
	}

	if _, err := ffThumbnail(context.Background(), tool, proto.ThumbnailParams{
		Input:   playlist,
		Times:   []float64{0.5},
		Outputs: []string{filepath.Join(dir, "thumb.jpg")},
	}); !errors.Is(err, ffmpeg.ErrUnsafeInput) {
		t.Fatalf("ffThumbnail(playlist) = %v, want ErrUnsafeInput", err)
	}

	// Leading dash path must also be rejected.
	if _, err := ffTranscode(context.Background(), tool, "j2", proto.TranscodeParams{
		Input:  "-malicious.mp4",
		Output: proto.Output{Path: filepath.Join(dir, "out2.mp4")},
	}, nil); !errors.Is(err, ffmpeg.ErrUnsafeInput) {
		t.Fatalf("ffTranscode(-dash) = %v, want ErrUnsafeInput", err)
	}
}
