package main

// Settings → Local API (M5): the server (on/off, port, base URL), access
// (API key, "Require the key", browser origins), LAN sharing (PIN, URLs),
// agents (MCP output, folder, per-agent voices) and the API reference
// (the endpoints, and the bundled viewer in a page of its own).

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// monoFont is the font of code and URLs.
const monoFont = "ui-monospace, SFMono-Regular, Menlo, monospace"

func (a *app) apiSettings() {
	cfg := a.prefs.API

	// The server.
	settingGroup(i18n.T("Server"), func() {
		on := cfg.Enabled
		settingRow("api-on", i18n.T("Run the Local API"), i18n.T("OpenAI-compatible speech and transcription, AudioSmith's own API and an MCP server for agents, on this Mac only."), func() {
			ui.Switch(localPtr(&on), "").Key("api-on-switch").Label(i18n.T("Run the Local API")).OnChange(func() {
				a.pullPtr(&on)
				defer a.bump()
				a.updateSettings(func(s *settings.Settings) { s.API.Enabled = on })
				a.applyAPI()
			})
		})
		settingRow("api-port", i18n.T("Port"), i18n.T("Clients connect to 127.0.0.1 at this port. Changing it breaks the configurations you gave out."), func() {
			numberInput(usePtr(a, &a.apiForm.port), 1024, 65535, 1, numOpts{Label: i18n.T("Port")})
			p := int(a.apiForm.port)
			uiButton(i18n.T("Apply")).Key("api-port-apply").Disabled(p == cfg.LoopbackPort() || p < 1024).OnClick(func() {
				defer a.bump()
				a.updateSettings(func(s *settings.Settings) { s.API.Port = p })
				a.applyAPI()
			})
		})
		settingBlock("api-status", func() { a.apiStatusRow() })
	})
	a.apiAccessSettings()
}

// apiStatusRow is the server's state and Copy base URL.
func (a *app) apiStatusRow() {
	c := ui.Current()
	t := curTheme(c)
	cfg := a.prefs.API
	ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
		switch {
		case !cfg.Enabled:
			ui.Text(i18n.T("Off")).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1))
		case a.apiErr != "":
			ui.Text(a.apiErr).Style(style.TextColor(style.Palette.Danger), style.Grow(1))
		case a.apiPort == 0:
			ui.Text(i18n.T("Starting…")).Style(style.TextColor(style.Palette.TextMuted), style.Grow(1))
		default:
			ui.Badge(i18n.T("Running"))
			ui.Text(a.apiBaseURL()).Style(style.Font(monoFont), style.Grow(1), style.SingleLine(true))
		}
		uiButton(i18n.T("Copy base URL")).Key("api-copy-url").Tooltip(i18n.T("The OpenAI base URL: %s", a.apiBaseURL()+"/v1")).OnClick(func() {
			defer a.bump()
			c.WriteClipboard(a.apiBaseURL() + "/v1")
			a.toast(i18n.T("Copied"))
		})
	})
}

// apiAccessSettings are the Local API's key, origins, sharing, agents
// and reference.
func (a *app) apiAccessSettings() {
	c := ui.Current()
	t := curTheme(c)
	cfg := a.prefs.API
	settingGroup(i18n.T("Access"), func() {
		keyDesc := i18n.T("No key. Programs on this Mac need none; send one to require it, or to reach AudioSmith over the network.")
		if a.apiHasKey {
			keyDesc = i18n.T("A key is saved in the Keychain. OpenAI SDKs send it as their api_key.")
		}
		settingRowNote("api-key", i18n.T("API key"), keyDesc, func() {
			label := i18n.T("Generate")
			if a.apiHasKey {
				label = i18n.T("Replace")
			}
			uiButton(label).Key("api-key-gen").OnClick(func() {
				defer a.bump()
				a.generateAPIKey()
			})
			uiButton(i18n.T("Revoke")).Key("api-key-revoke").Disabled(!a.apiHasKey).OnClick(func() {
				defer a.bump()
				a.revokeAPIKey()
			})
		})
		if a.apiNewKey != "" {
			settingFoot("api-new-key-foot", func() { a.apiNewKeyRow() })
		}
		require := cfg.RequireKey
		settingRow("api-require", i18n.T("Require the key on this Mac too"), i18n.T("Every client must send the key, also programs on this Mac. Health and the API reference stay open."), func() {
			reqSig := ui.NewSignal(require)
			ui.Switch(reqSig, "").Key("api-require-switch").Label(i18n.T("Require the key on this Mac too")).Disabled(!a.apiHasKey && !require).OnChange(func() {
				v := reqSig.Peek()
				a.updateSettings(func(s *settings.Settings) { s.API.RequireKey = v })
				a.bump()
			})
		})
		settingRow("api-origins-head", i18n.T("Browser origins allowed"), i18n.T("One per line, such as http://localhost:5173. Web pages from other origins cannot call the API."), func() {})
		settingFoot("api-origins-foot", func() {
			uiTextArea(usePtr(a, &a.apiForm.origins)).Key("api-origins").Style(style.Height(px(t, 52)), style.Font(monoFont)).Label(i18n.T("Browser origins allowed"))
			ui.Row().Key("api-origins-row").Style(style.Justify(style.End)).Children(func() {
				origins := splitLines(a.apiForm.origins)
				uiButton(i18n.T("Save")).Key("api-origins-save").Disabled(slices.Equal(origins, cfg.Origins)).OnClick(func() {
					defer a.bump()
					a.updateSettings(func(s *settings.Settings) { s.API.Origins = origins })
				})
			})
		})

		// LAN sharing.
	})
	settingGroup(i18n.T("Sharing on the local network"), func() {
		sharing := a.apiShare != nil
		settingRow("api-share", i18n.T("Share with other devices"), i18n.T("Opens port %d on your network. Devices need the PIN below for speech, transcription and voices; the key for everything else. Until you turn it off or quit.", cfg.LANPort()), func() {
			shareSig := ui.NewSignal(sharing)
			ui.Switch(shareSig, "").Key("api-share-switch").Label(i18n.T("Share with other devices")).Disabled(a.apiPort == 0 && !sharing).OnChange(func() {
				if shareSig.Peek() {
					a.startSharing()
				} else {
					a.stopSharing()
				}
				a.bump()
			})
		})
		if a.apiShareE != "" {
			settingFoot("api-share-err", func() { ui.Text(a.apiShareE).Style(style.TextColor(style.Palette.Danger)) })
		}
		if sh := a.apiShare; sh != nil {
			settingFoot("api-share-foot", func() { a.apiShareInfo(sh) })
		}
	})
	a.apiAgentSettings()
}

// apiShareInfo is LAN sharing's PIN and addresses.
func (a *app) apiShareInfo(sh *api.Share) {
	c := ui.Current()
	t := curTheme(c)
	muted := func(s string) { ui.Text(s).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted)) }
	ui.Column().Key("api-share-info").Style(style.Gap(px(t, 6)), style.Padding(px(t, 12)), style.Radius(px(t, radiusCard)), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Gap(px(t, 12)), style.Align(style.Center)).Children(func() {
			ui.Text(i18n.T("PIN")).Style(style.TextColor(style.Palette.TextMuted))
			ui.Text(sh.PIN[:len(sh.PIN)/2]+" "+sh.PIN[len(sh.PIN)/2:]).Style(style.Font(monoFont), style.FontSize(px(t, 22)), style.FontWeight(style.Bold), style.Grow(1))
			// Code review 11-03 M1: a new PIN, which also ends a lock.
			uiButton(i18n.T("New PIN")).Key("api-share-renew").OnClick(func() {
				defer a.bump()
				a.renewPIN()
			})
		})
		if sh.Locked {
			ui.Text(i18n.T("Too many wrong PINs from several devices: the PIN is paused until %s. Make a new PIN to use sharing now; the API key still works.", sh.Until.Local().Format("15:04"))).Key("api-share-locked").
				Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
		} else if sh.Limited > 0 {
			ui.Text(i18n.N(sh.Limited, "%d device sent too many wrong PINs or keys and is refused for a few minutes.", "%d devices sent too many wrong PINs or keys and are refused for a few minutes.", sh.Limited)).Key("api-share-limited").
				Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		}
		if len(sh.URLs) == 0 {
			muted(i18n.T("This Mac has no address on a local network."))
		}
		for i, u := range sh.URLs {
			ui.Row().Key("share-url-"+strconv.Itoa(i)).Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
				ui.Text(u+"/v1").Style(style.Font(monoFont), style.Grow(1), style.SingleLine(true))
				uiButton(i18n.T("Copy")).Key("copy").OnClick(func() {
					defer a.bump()
					c.WriteClipboard(u + "/v1")
					a.toast(i18n.T("Copied"))
				})
			})
		}
		muted(i18n.T("Send the PIN as the X-AudioSmith-Pin header, or add ?pin=%s to the URL. Anyone on this network with the PIN can make speech with your voices.", sh.PIN))
	})
}

// apiAgentSettings are the agents' (MCP) settings and the API reference.
func (a *app) apiAgentSettings() {
	settingGroup(i18n.T("Agents (MCP)"), func() {
		settingRow("api-mcp-output", i18n.T("Audio for agents"), i18n.T("How generate_speech hands back audio: in the answer, as a WAV file in the folder below, or both."), func() {
			segmentedStyle(usePtr(a, &a.apiForm.output), i18n.T("Both"), i18n.T("Inline"), i18n.T("File")).Key("api-output-seg").Label(i18n.T("Audio for agents")).OnChange(func() {
				a.pullPtr(&a.apiForm.output)
				defer a.bump()
				mode := []string{settings.MCPOutputBoth, settings.MCPOutputInline, settings.MCPOutputFile}[a.apiForm.output]
				a.updateSettings(func(s *settings.Settings) { s.API.MCPOutput = mode })
			})
		})
		settingRowNote("api-mcp-dir", i18n.T("Folder for agents' audio"), a.apiSandbox(), func() {
			uiButton(i18n.T("Choose")).Key("api-dir-choose").OnClick(func() {
				defer a.bump()
				a.chooseAPIDir()
			})
			uiButton(i18n.T("Show in Finder")).Key("api-dir-reveal").OnClick(func() {
				defer a.bump()
				a.revealAPIDir()
			})
		})
		a.apiBindings()

		// Reference.
	})
	settingGroup(i18n.T("API reference"), func() {
		settingRowNote("api-ref", i18n.T("OpenAPI description"), a.apiBaseURL()+"/openapi.json", func() {
			uiButton(i18n.T("Open the reference")).Key("api-ref-open").Disabled(a.apiPort == 0).OnClick(func() {
				defer a.bump()
				a.navigate("/api-reference")
			})
			uiButton(i18n.T("Open in the browser")).Key("api-ref-browser").Disabled(a.apiPort == 0).OnClick(func() {
				defer a.bump()
				go mygo.Shell.OpenExternal(a.apiBaseURL() + "/docs")
			})
		})
		settingBlock("api-ops-block", func() { a.apiOperations() })
	})
}

// apiOperations is the folded list of the API's endpoints.
func (a *app) apiOperations() {
	c := ui.Current()
	t := curTheme(c)
	collapsible(i18n.T("Endpoints"), usePtr(a, &a.apiForm.ops), nil, func() {
		ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
			tag := ""
			for i, op := range api.Operations() {
				if op.Tag != tag {
					tag = op.Tag
					ui.Text(tag).Key("tag-"+tag).Style(style.FontWeight(style.Bold), style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted), style.Padding(px(t, 6), 0, px(t, 2), 0))
				}
				ui.Row().Key("op-"+strconv.Itoa(i)).Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
					ui.Text(op.Method).Style(style.Font(monoFont), style.FontSize(px(t, 11)), style.FontWeight(style.Bold), style.Width(px(t, 52)), style.TextColor(methodColor(t, op.Method)))
					ui.Text(op.Path).Style(style.Font(monoFont), style.FontSize(px(t, 12)), style.Width(px(t, 230)), style.SingleLine(true))
					ui.Text(op.Summary).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.SingleLine(true))
				})
			}
		})
	}).Key("api-ops")

}

// methodColor tints an HTTP method.
func methodColor(t *ui.Theme, m string) style.Color {
	switch m {
	case "GET":
		return t.Success
	case "POST":
		return t.Accent
	case "DELETE":
		return t.Danger
	}
	return t.Warning
}

// apiBindings is the per-agent voices list.
func (a *app) apiBindings() {
	labels, ids := a.apiVoiceOptions()
	settingRow("api-bindings", i18n.T("Each agent's voice"), i18n.T("Agents are told apart by the X-AudioSmith-Client header (Integrations' setups send it), else by their MCP name."), func() {})
	settingFoot("api-bindings-foot", func() { a.apiBindingList(labels, ids) })
}

// apiBindingList is the agents' voices, the row adding one, and the
// agents seen.
func (a *app) apiBindingList(labels, ids []string) {
	c := ui.Current()
	t := curTheme(c)
	cfg := a.prefs.API
	for i, b := range cfg.Bindings {
		ui.Row().Key("binding-"+b.Client).Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
			ui.Text(b.Client).Style(style.Font(monoFont), style.Width(px(t, 160)), style.SingleLine(true))
			name := labels[0]
			if j := slices.Index(ids, b.Voice); j >= 0 {
				name = labels[j]
			}
			ui.Text(name).Style(style.Grow(1), style.SingleLine(true))
			uiButton(i18n.T("Remove")).Key("remove").OnClick(func() {
				defer a.bump()
				idx := i
				a.updateSettings(func(s *settings.Settings) {
					if idx < len(s.API.Bindings) {
						s.API.Bindings = slices.Delete(slices.Clone(s.API.Bindings), idx, idx+1)
					}
				})
			})
		})
	}
	f := &a.apiForm
	var seen []string
	for _, cl := range a.apiClients {
		if _, bound := cfg.Binding(cl.ID); !bound {
			seen = append(seen, cl.ID)
		}
	}
	for _, s := range []string{"claude-code", "cursor", "codex-cli", "workbuddy", "dsh", "qwenwork", "gemini-cli"} {
		if _, bound := cfg.Binding(s); !bound && !slices.Contains(seen, s) {
			seen = append(seen, s)
		}
	}
	ui.Row().Key("binding-new").Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
		uiCombobox(usePtr(a, &f.newClient), seen).Key("binding-client").Style(style.Width(px(t, 160))).Label(i18n.T("Agent"))
		if f.newVoice == "" {
			f.newVoice = labels[0]
		}
		uiSelect(usePtr(a, &f.newVoice), labels).Key("binding-voice").Style(style.Grow(1)).Label(i18n.T("Voice"))
		client := strings.TrimSpace(f.newClient)
		_, exists := cfg.Binding(client)
		uiButton(i18n.T("Add")).Key("binding-add").Disabled(client == "" || exists).OnClick(func() {
			defer a.bump()
			voice := ""
			if j := slices.Index(labels, f.newVoice); j >= 0 {
				voice = ids[j]
			}
			a.updateSettings(func(s *settings.Settings) {
				s.API.Bindings = append(slices.Clone(s.API.Bindings), settings.APIBinding{Client: client, Voice: voice})
			})
			f.newClient = ""
		})
	})
	if len(a.apiClients) > 0 {
		var parts []string
		for _, cl := range a.apiClients {
			parts = append(parts, i18n.T("%s (%s, %d calls)", cl.ID, i18n.DateTime(cl.LastSeen), cl.Calls))
		}
		ui.Text(i18n.T("Agents seen since AudioSmith started: %s", strings.Join(parts, " · "))).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
	}
}

// apiVoiceOptions are the voices a binding may name: the default, then
// the saved voices.
func (a *app) apiVoiceOptions() (labels, ids []string) {
	labels, ids = []string{i18n.T("The default voice")}, []string{""}
	for _, v := range a.voices {
		labels, ids = append(labels, v.Name), append(ids, v.ID)
	}
	return labels, ids
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, strings.TrimRight(l, "/"))
		}
	}
	return out
}

// chooseAPIDir picks the agents' folder.
func (a *app) chooseAPIDir() {
	a.openFile(mygo.OpenDialogOptions{Title: i18n.T("Folder for agents' audio"), Directory: true, CreateDirectories: true}, func(dir string) {
		a.updateSettings(func(s *settings.Settings) { s.API.MCPDir = dir })
	})
}

// revealAPIDir shows the agents' folder (made if needed).
func (a *app) revealAPIDir() {
	dir := a.apiSandbox()
	a.async(func() {
		mkdirAll(dir)
		mygo.Shell.OpenPath(dir)
	})
}

// apiNewKeyRow is a key just made: shown once, to copy.
func (a *app) apiNewKeyRow() {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key("api-new-key").Style(style.Gap(px(t, 8)), style.Align(style.Center), style.Padding(px(t, 8)), style.Radius(px(t, radiusControl)), style.Background(style.Palette.Surface)).Children(func() {
		ui.Text(a.apiNewKey).Style(style.Font(monoFont), style.Grow(1), style.SingleLine(true))
		uiButton(i18n.T("Copy")).Key("api-key-copy").OnClick(func() {
			defer a.bump()
			c.WriteClipboard(a.apiNewKey)
			a.toast(i18n.T("Copied"))
		})
		uiButton(i18n.T("Done")).Key("api-key-hide").OnClick(func() {
			defer a.bump()
			a.apiNewKey = ""
		})
	})
	caption(i18n.T("Copy it now: AudioSmith keeps it only in the Keychain and does not show it again."))
}
