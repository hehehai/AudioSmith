package main

// Agent connection and local configuration status (thread #276):
// combines live MCP sessions (mcp.Server.ActiveClients), recent calls
// (apiClients / mcp.Server.Clients) and a read-only background probe of
// each agent's local config and skill files. Disk I/O never runs during
// UI build and never reads or logs secret values.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	mcpsrv "github.com/hehehai/AudioSmith/internal/mcp"
)

// agentConnStatus is the cached status shown for one MCP agent integration.
type agentConnStatus struct {
	connected      bool
	connCount      int
	lastSeen       time.Time
	configured     bool
	skillInstalled bool
}

type agentDiskStatus struct {
	configured     bool
	skillInstalled bool
}

// integHomeDir resolves the home folder for read-only local config probes.
// Tests replace it with t.TempDir().
var integHomeDir = os.UserHomeDir

// integStatusCooldown limits automatic disk rescans from rapid MCP events.
var integStatusCooldown = 2 * time.Second

// integConfigMaxBytes caps how much of a local config file we read.
const integConfigMaxBytes = 2 << 20

// isMCPAgent reports whether slug is an MCP agent card that shows connection
// and local configuration status.
func isMCPAgent(slug string) bool {
	_, ok := promptAgents[slug]
	return ok
}

// matchAgentClient reports whether an MCP client identifier belongs to slug.
func matchAgentClient(slug, client string) bool {
	c := strings.ToLower(strings.TrimSpace(client))
	if c == "" {
		return false
	}
	switch slug {
	case "claude-code":
		return c == "claude-code" || c == "claude"
	case "cursor":
		return c == "cursor"
	case "codex":
		return c == "codex-cli" || c == "codex" || c == "openai-codex"
	case "workbuddy":
		return c == "workbuddy" || c == "workbuddy-ai"
	case "dsh":
		return c == "dsh" || c == "deepseek-harness" || c == "deepseek_harness"
	case "qwen":
		return c == "qwenwork" || c == "qwen" || c == "qwen_work" || c == "qwenworkcn"
	case "gemini-cli":
		return c == "gemini-cli" || c == "gemini"
	case "mcp":
		return true
	}
	return false
}

// onDevelopersPage reports whether the main router is showing /developers or
// any sub-page under it.
func (a *app) onDevelopersPage() bool {
	p := a.router.Path()
	return p == "/developers" || strings.HasPrefix(p, "/developers/")
}

// agentStatusOf returns the cached status for slug without performing I/O.
func (a *app) agentStatusOf(slug string) agentConnStatus {
	if a.integStatus == nil {
		return agentConnStatus{}
	}
	return a.integStatus[slug]
}

// knownMCPClients merges in-memory client history with live MCP server stats.
func (a *app) knownMCPClients() []mcpsrv.Client {
	if a.apiMCP != nil {
		if live := a.apiMCP.Clients(); len(live) > 0 {
			a.apiClients = live
		}
	}
	return a.apiClients
}

// mergeLiveIntegStatus updates connected/connCount/lastSeen from in-memory
// MCP server state without touching disk. Main thread only.
func (a *app) mergeLiveIntegStatus() bool {
	if a.integStatus == nil {
		a.integStatus = make(map[string]agentConnStatus, len(promptAgents))
	}
	var active []string
	var anyConnected bool
	if a.apiMCP != nil {
		active = a.apiMCP.ActiveClients()
		anyConnected = a.apiMCP.AgentConnected()
	}
	clients := a.knownMCPClients()
	changed := false
	for slug := range promptAgents {
		prev := a.integStatus[slug]
		next := agentConnStatus{
			configured:     prev.configured,
			skillInstalled: prev.skillInstalled,
		}
		for _, cl := range active {
			if matchAgentClient(slug, cl) {
				next.connected = true
				next.connCount++
			}
		}
		if slug == "mcp" && !next.connected && anyConnected {
			next.connected = true
			next.connCount = 1
		}
		for _, cl := range clients {
			if matchAgentClient(slug, cl.ID) && cl.LastSeen.After(next.lastSeen) {
				next.lastSeen = cl.LastSeen
			}
		}
		if next != prev {
			a.integStatus[slug] = next
			changed = true
		}
	}
	return changed
}

// onMCPStatusChanged reacts to MCP connect/disconnect/client-set events on
// the main thread without causing redraws when the window is hidden or away.
func (a *app) onMCPStatusChanged() {
	a.mergeLiveIntegStatus()
	if a.refresh.paused || !a.onDevelopersPage() {
		a.integStatusDirty = true
		return
	}
	a.refreshIntegStatus(false)
}

// refreshIntegStatus updates live MCP state immediately and schedules a
// deduplicated background probe of local agent configs and skills.
func (a *app) refreshIntegStatus(force bool) {
	a.mergeLiveIntegStatus()
	if !force && !a.integStatusDirty && !a.integStatusAt.IsZero() && time.Since(a.integStatusAt) < integStatusCooldown {
		return
	}
	if a.integStatusBusy {
		a.integStatusAgain = true
		if force {
			a.integStatusDirty = true
		}
		return
	}
	a.integStatusBusy = true
	a.integStatusAgain = false
	a.integStatusDirty = false
	a.integStatusGen++
	gen := a.integStatusGen
	homeFn := integHomeDir
	a.async(func() {
		var disk map[string]agentDiskStatus
		if home, err := homeFn(); err == nil && home != "" {
			disk = scanAgentDiskStatus(home)
		}
		a.post(func() {
			a.integStatusBusy = false
			if gen == a.integStatusGen {
				if a.integStatus == nil {
					a.integStatus = make(map[string]agentConnStatus, len(promptAgents))
				}
				for slug := range promptAgents {
					cur := a.integStatus[slug]
					if d, ok := disk[slug]; ok {
						cur.configured = d.configured
						cur.skillInstalled = d.skillInstalled
					} else {
						cur.configured = false
						cur.skillInstalled = false
					}
					a.integStatus[slug] = cur
				}
				a.mergeLiveIntegStatus()
				a.integStatusAt = time.Now()
			}
			if a.integStatusAgain {
				a.integStatusAgain = false
				a.refreshIntegStatus(true)
			}
		})
	})
}

// scanAgentDiskStatus performs read-only existence/entry checks under home.
func scanAgentDiskStatus(home string) map[string]agentDiskStatus {
	out := make(map[string]agentDiskStatus, len(promptAgents))
	for slug := range promptAgents {
		out[slug] = agentDiskStatus{
			configured:     detectAgentConfig(home, slug),
			skillInstalled: detectAgentSkill(home, slug),
		}
	}
	return out
}

func detectAgentConfig(home, slug string) bool {
	switch slug {
	case "claude-code":
		return hasJSONMCPServer(filepath.Join(home, ".claude.json")) ||
			hasJSONMCPServer(filepath.Join(home, ".claude", "settings.json"))
	case "cursor":
		return hasJSONMCPServer(filepath.Join(home, ".cursor", "mcp.json"))
	case "codex":
		return hasCodexMCPServer(filepath.Join(home, ".codex", "config.toml"))
	case "workbuddy":
		return hasJSONMCPServer(filepath.Join(home, ".workbuddy-ai", "mcp.json")) ||
			hasJSONMCPServer(filepath.Join(home, ".workbuddy", ".mcp.json"))
	case "dsh":
		return hasDSHMCPServer(filepath.Join(home, ".dsh", "profiles", "desktop", "cordis.patch.yml")) ||
			hasDSHMCPServer(filepath.Join(home, ".dsh", "profiles", "desktop", "cordis.yml"))
	case "qwen":
		return hasJSONMCPServer(filepath.Join(home, ".qwenworkcn", "mcp.json"))
	case "gemini-cli":
		return hasJSONMCPServer(filepath.Join(home, ".gemini", "settings.json"))
	}
	return false
}

func detectAgentSkill(home, slug string) bool {
	if slug == "workbuddy" {
		return fileExists(filepath.Join(home, ".workbuddy-ai", "skills", skillName, "SKILL.md")) ||
			fileExists(filepath.Join(home, ".workbuddy", "skills", skillName, "SKILL.md"))
	}
	base := strings.TrimPrefix(agentSkillsBaseIn(home, slug), "~/")
	if base == "" {
		return false
	}
	return fileExists(filepath.Join(home, base, skillName, "SKILL.md"))
}

func readSmallFile(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, integConfigMaxBytes))
	if err != nil {
		return nil, false
	}
	return data, true
}

// hasJSONMCPServer checks only whether top-level mcpServers contains an
// "audiosmith" key (case-insensitive), without parsing values or secrets.
func hasJSONMCPServer(path string) bool {
	data, ok := readSmallFile(path)
	if !ok {
		return false
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return false
	}
	for k := range doc.MCPServers {
		if strings.EqualFold(strings.TrimSpace(k), "audiosmith") {
			return true
		}
	}
	return false
}

// hasCodexMCPServer checks ~/.codex/config.toml for [mcp_servers.audiosmith
// or [mcp_servers."audiosmith" (case-insensitive, ignoring comments).
func hasCodexMCPServer(path string) bool {
	data, ok := readSmallFile(path)
	if !ok {
		return false
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "[mcp_servers.audiosmith") ||
			strings.HasPrefix(low, `[mcp_servers."audiosmith"`) ||
			strings.HasPrefix(low, `[mcp_servers.'audiosmith'`) {
			return true
		}
	}
	return false
}

// hasDSHMCPServer checks DSH YAML files for an audiosmith entry (case-insensitive,
// ignoring YAML comments).
func hasDSHMCPServer(path string) bool {
	data, ok := readSmallFile(path)
	if !ok {
		return false
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		if strings.Contains(strings.ToLower(line), "audiosmith") {
			return true
		}
	}
	return false
}
