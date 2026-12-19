package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/i18n"
	mcpsrv "github.com/hehehai/AudioSmith/internal/mcp"
	"github.com/hehehai/AudioSmith/internal/settings"
)

func useTestIntegHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	prevInteg, prevSkill := integHomeDir, skillHome
	integHomeDir = func() (string, error) { return home, nil }
	skillHome = func() (string, error) { return home, nil }
	t.Cleanup(func() {
		integHomeDir = prevInteg
		skillHome = prevSkill
	})
	return home
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type testHeaderRT struct{ h http.Header }

func (r testHeaderRT) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range r.h {
		req.Header[k] = v
	}
	return http.DefaultTransport.RoundTrip(req)
}

func connectTestMCP(t *testing.T, baseURL, infoName string, hdr http.Header) *sdk.ClientSession {
	t.Helper()
	hc := &http.Client{Transport: testHeaderRT{hdr}}
	c := sdk.NewClient(&sdk.Implementation{Name: infoName, Version: "1.0"}, nil)
	cs, err := c.Connect(context.Background(), &sdk.StreamableClientTransport{
		Endpoint:   baseURL + "/mcp",
		HTTPClient: hc,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// TestIntegrationsConfigDetection verifies read-only detection of local MCP
// configs and installed skills for all supported agents, including WorkBuddy's
// ~/.workbuddy fallback and comment/invalid-file negatives.
func TestIntegrationsConfigDetection(t *testing.T) {
	home := useTestIntegHome(t)

	// Empty home: nothing configured or installed.
	empty := scanAgentDiskStatus(home)
	for slug, st := range empty {
		if st.configured || st.skillInstalled {
			t.Fatalf("%s on empty home: %+v", slug, st)
		}
	}

	// Commented-out entries and unrelated MCP servers do not match.
	writeTestFile(t, filepath.Join(home, ".codex", "config.toml"), "# [mcp_servers.audiosmith]\n[mcp_servers.other]\nurl = \"http://127.0.0.1:9999\"\n")
	writeTestFile(t, filepath.Join(home, ".dsh", "profiles", "desktop", "cordis.patch.yml"), "# serverName: audiosmith\nplugins: {}\n")
	writeTestFile(t, filepath.Join(home, ".qwenworkcn", "mcp.json"), `{"mcpServers":{"other":{"url":"http://127.0.0.1:1"}}}`)
	writeTestFile(t, filepath.Join(home, ".gemini", "settings.json"), `{not valid json`)
	neg := scanAgentDiskStatus(home)
	for _, slug := range []string{"codex", "dsh", "qwen", "gemini-cli"} {
		if neg[slug].configured {
			t.Errorf("%s falsely detected as configured", slug)
		}
	}

	// Write valid configs for WorkBuddy, DSH, QwenWork, Codex, Gemini CLI.
	writeTestFile(t, filepath.Join(home, ".workbuddy-ai", "mcp.json"), `{"mcpServers":{"AudioSmith":{"type":"streamable-http","url":"http://127.0.0.1:3901/mcp"}}}`)
	writeTestFile(t, filepath.Join(home, ".dsh", "profiles", "desktop", "cordis.patch.yml"), "plugins:\n  \"@deepseek-ai/dsh-mcp-client\":\n    servers:\n      - serverName: audiosmith\n        transport: stdio\n")
	writeTestFile(t, filepath.Join(home, ".qwenworkcn", "mcp.json"), `{"mcpServers":{"audiosmith":{"type":"streamable-http","url":"http://127.0.0.1:3901/mcp","enabled":true}}}`)
	writeTestFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.audiosmith]\nurl = \"http://127.0.0.1:3901/mcp\"\n")
	writeTestFile(t, filepath.Join(home, ".gemini", "settings.json"), `{"mcpServers":{"audiosmith":{"httpUrl":"http://127.0.0.1:3901/mcp"}}}`)
	// Skill-only for Cursor.
	writeTestFile(t, filepath.Join(home, ".cursor", "skills", "audiosmith", "SKILL.md"), "---\nname: audiosmith\n---\n")

	got := scanAgentDiskStatus(home)
	for _, slug := range []string{"workbuddy", "dsh", "qwen", "codex", "gemini-cli"} {
		if !got[slug].configured {
			t.Errorf("%s: configured = false, want true", slug)
		}
	}
	if got["cursor"].configured || !got["cursor"].skillInstalled {
		t.Errorf("cursor: %+v, want skillInstalled only", got["cursor"])
	}
	if got["claude-code"].configured || got["claude-code"].skillInstalled {
		t.Errorf("claude-code: %+v, want unconfigured", got["claude-code"])
	}

	// WorkBuddy fallback: when ~/.workbuddy-ai does not exist but ~/.workbuddy does.
	home2 := t.TempDir()
	writeTestFile(t, filepath.Join(home2, ".workbuddy", ".mcp.json"), `{"mcpServers":{"audiosmith":{"url":"http://127.0.0.1:3901/mcp"}}}`)
	if dir := agentSkillsBaseIn(home2, "workbuddy"); dir != "~/.workbuddy/skills" {
		t.Errorf("workbuddy fallback skills dir = %q, want ~/.workbuddy/skills", dir)
	}
	writeTestFile(t, filepath.Join(home2, ".workbuddy", "skills", "audiosmith", "SKILL.md"), "---\nname: audiosmith\n---\n")
	got2 := scanAgentDiskStatus(home2)
	if !got2["workbuddy"].configured || !got2["workbuddy"].skillInstalled {
		t.Errorf("workbuddy fallback: %+v, want configured + skillInstalled", got2["workbuddy"])
	}
}

// TestIntegrationsLiveStatusUI exercises Connected, Configured, Skill only,
// Not configured, multi-client generic MCP count, and the Refresh button on
// both the Developers overview list and agent detail pages.
func TestIntegrationsLiveStatusUI(t *testing.T) {
	home := useTestIntegHome(t)
	a, _, tt := newTestApp(t)
	tt.Resize(1200, 1200)
	startTestAPI(t, a)

	// Configure DSH on disk; install skill only for Cursor.
	writeTestFile(t, filepath.Join(home, ".dsh", "profiles", "desktop", "cordis.patch.yml"), "plugins:\n  \"@deepseek-ai/dsh-mcp-client\":\n    servers:\n      - serverName: audiosmith\n")
	writeTestFile(t, filepath.Join(home, ".cursor", "skills", "audiosmith", "SKILL.md"), "---\nname: audiosmith\n---\n")

	a.navigate("/developers")
	tt.Frame()
	if !tt.HasText("Configured") || !tt.HasText("Skill only") || !tt.HasText("Not configured") {
		t.Fatalf("overview statuses missing: %q", tt.Texts())
	}

	// Detail page for configured-but-disconnected DSH.
	a.navigate("/developers/dsh")
	tt.Frame()
	if !tt.HasText("Configured, waiting for connection") {
		t.Fatalf("dsh detail status: %q", tt.Texts())
	}

	// Detail page for skill-only Cursor.
	a.navigate("/developers/cursor")
	tt.Frame()
	if !tt.HasText("Skill installed, MCP not configured") {
		t.Fatalf("cursor detail status: %q", tt.Texts())
	}

	// Detail page for unconfigured Gemini CLI -> write config -> click Refresh.
	a.navigate("/developers/gemini-cli")
	tt.Frame()
	if !tt.HasText("Not configured") {
		t.Fatalf("gemini-cli initial status: %q", tt.Texts())
	}
	writeTestFile(t, filepath.Join(home, ".gemini", "settings.json"), `{"mcpServers":{"audiosmith":{"httpUrl":"http://127.0.0.1:3901/mcp"}}}`)
	if err := tt.Click("Refresh"); err != nil {
		t.Fatalf("click Refresh: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Configured, waiting for connection") {
		t.Fatalf("gemini-cli after Refresh: %q", tt.Texts())
	}

	// Connect two live MCP clients: WorkBuddy (via header) and QwenWork (via clientInfo).
	c1 := connectTestMCP(t, a.apiBaseURL(), "wb-client", http.Header{
		api.HeaderClient:       {"workbuddy"},
		mcpsrv.HeaderTransport: {"stdio"},
	})
	c2 := connectTestMCP(t, a.apiBaseURL(), "qwenwork", http.Header{
		mcpsrv.HeaderTransport: {"stdio"},
	})
	waitUntil(t, func() bool {
		return len(a.apiMCP.ActiveClients()) == 2
	})
	a.refreshIntegStatus(true)

	// Detail page for WorkBuddy shows Connected.
	a.navigate("/developers/workbuddy")
	tt.Frame()
	if !tt.HasText("Connected") {
		t.Fatalf("workbuddy connected detail: %q", tt.Texts())
	}

	// Generic MCP detail page shows Connected · 2.
	a.navigate("/developers/mcp")
	tt.Frame()
	if !tt.HasText("Connected · 2") {
		t.Fatalf("mcp multi-client detail: %q", tt.Texts())
	}

	// Overview list shows Connected · 2 and Connected.
	a.navigate("/developers")
	tt.Frame()
	if !tt.HasText("Connected · 2") || !tt.HasText("Connected") {
		t.Fatalf("overview live connected: %q", tt.Texts())
	}

	// Non-MCP page has no agent status pill.
	a.navigate("/developers/openai-sdk")
	tt.Frame()
	if tt.HasText("Configured, waiting for connection") || tt.HasText("Not configured") {
		t.Fatalf("non-MCP page unexpectedly shows agent status: %q", tt.Texts())
	}

	// Disconnect both; simulate recent lastSeen in apiClients -> Configured + Last request.
	c1.Close()
	c2.Close()
	waitUntil(t, func() bool { return !a.apiMCP.AgentConnected() })
	tt.Frame()
	a.apiClients = []mcpsrv.Client{{ID: "workbuddy", Name: "wb-client 1.0", LastSeen: time.Now(), Calls: 3}}
	a.refreshIntegStatus(true)
	a.navigate("/developers/workbuddy")
	tt.Frame()
	if !tt.HasText("Configured, waiting for connection") || !tt.HasText("Last request: Just now") {
		t.Fatalf("workbuddy after disconnect with lastSeen: %q", tt.Texts())
	}
}

// TestNewAgentDetailPagesAndBack verifies WorkBuddy, DSH, QwenWork, and Gemini CLI
// detail pages, localized QwenWork title, prompt/manual blocks/skill generation,
// and returning via the fixed header "Back to Developers" button.
func TestNewAgentDetailPagesAndBack(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })
	useTestIntegHome(t)
	a, _, tt := newTestApp(t)
	a.updateSettings(func(s *settings.Settings) { s.API.Port = 4123 })
	tt.Resize(1200, 1600)

	cases := []struct {
		slug        string
		titleEn     string
		titleZh     string
		promptCheck string
		manualCheck string
	}{
		{"workbuddy", "WorkBuddy", "WorkBuddy", "~/.workbuddy-ai/mcp.json", `"timeout": 600000`},
		{"dsh", "DSH", "DSH", "@deepseek-ai/dsh-mcp-client", "serverName: audiosmith"},
		{"qwen", "QwenWork", "千问 (QwenWork)", "~/.qwenworkcn/mcp.json", `"enabled": true`},
		{"gemini-cli", "Gemini CLI", "Gemini CLI", "~/.gemini/settings.json", `"httpUrl": "http://127.0.0.1:4123/mcp"`},
	}

	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			i18n.SetLocale("en")
			a.integManual = false
			a.navigate("/developers/" + tc.slug)
			tt.Frame()
			if !tt.HasText(tc.titleEn) || !tt.HasText("Agent setup prompt") || !tt.HasText("Agent skill") {
				t.Fatalf("%s detail missing expected cards: %q", tc.slug, tt.Texts())
			}
			// Prompt contains expected setup instructions and port.
			prompt := agentPrompt(tc.slug, a.promptEnvOf())
			if !strings.Contains(prompt, tc.promptCheck) || !strings.Contains(prompt, "127.0.0.1:4123/mcp") {
				t.Fatalf("%s prompt missing %q:\n%s", tc.slug, tc.promptCheck, prompt)
			}
			// Open Manual setup collapsible and verify block snippet.
			if err := tt.Click("Manual setup"); err != nil {
				t.Fatalf("%s open manual setup: %v", tc.slug, err)
			}
			tt.Frame()
			tt.Frame()
			if !tt.HasText(tc.manualCheck) {
				t.Fatalf("%s manual setup missing %q", tc.slug, tc.manualCheck)
			}
			// Click fixed header back button to return to /developers.
			if err := tt.Click("Back to Developers"); err != nil {
				t.Fatalf("%s header back: %v", tc.slug, err)
			}
			tt.Frame()
			if a.shownPath() != "/developers" {
				t.Fatalf("%s after Back to Developers: got %s, want /developers", tc.slug, a.shownPath())
			}
			// Verify localized title and skill size across all 4 languages.
			in, _ := integrationBySlug(tc.slug)
			for _, lang := range []string{"en", "zh-Hans", "ja", "es"} {
				i18n.SetLocale(lang)
				wantTitle := tc.titleEn
				if lang == "zh-Hans" {
					wantTitle = tc.titleZh
				}
				if got := integTitle(in); got != wantTitle {
					t.Errorf("%s %s integTitle = %q, want %q", tc.slug, lang, got, wantTitle)
				}
				if sk := agentSkill(tc.slug, a.promptEnvOf()); len(sk) == 0 || len(sk) > 25<<10 {
					t.Errorf("%s %s SKILL.md size = %d", tc.slug, lang, len(sk))
				}
			}
		})
	}
}
