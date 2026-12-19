package main

// Developers (/developers, 0.5 F1; laid out in F6 after ElevenLabs'
// Developers overview): on top a card 「接入你的 Agent」 — a segmented
// 编程代理 | MCP | cURL, the snippet with Copy, and whether a client has
// called yet — then quick links (API reference, the skill, Local API
// settings) and the apps and agents with their setups
// (/developers/{slug}). The Local API's settings (/developers/api) and
// the tools (/developers/tools: A/B voices, Convert, Rate fit, Direction,
// File probe, Watermark) are the other tabs. Settings → Integrations
// points here.

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/api"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// developerTabs are the tabs' paths.
var developerTabs = []string{"/developers", "/developers/api", "/developers/tools"}

// developersPage is the page; slug ("" none) an integration's setup.
func (a *app) developersPage(slug string) {
	c := ui.Current()
	t := c.Theme()
	apiRef := func(bool) {
		ghostIconButton(icons.Programming, i18n.T("API reference")).Label(i18n.T("API reference")).Disabled(a.apiPort == 0).OnClick(func() {
			defer a.bump()
			a.navigate("/api-reference")
		})
	}
	if slug != "" {
		title := slug
		if in, ok := integrationBySlug(slug); ok {
			title = integTitle(in)
		}
		pageHeaderBar(pageHead{
			title:  title,
			parent: pageTitle("/developers"),
			up:     "/developers",
			tools:  apiRef,
		})
	} else {
		// The sections as a segmented control in the header, after the
		// title, as Voices' 发现 | 我的 (user, 10-31: not underlined tabs).
		headerHost.inline = func() {
			headerFit(segmentedTabs("dev-tab", usePtr(a, &a.devTab), i18n.T("Overview"), i18n.T("Local API"), i18n.T("Tools"))).
				Label(i18n.T("Developer sections")).Style(s.NoShrink(true)).OnChange(func() {
				a.pullPtr(&a.devTab)
				defer a.bump()
				a.navigate(developerTabs[a.devTab])
			})
		}
		pageHeader(i18n.T("Developers"), func() { apiRef(false) })
	}
	scrollView(a, "dev-main").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp4))).Children(func() {
			if slug != "" {
				a.integrationDetail(slug)
				return
			}
			animatedTabContent("dev-body", a.devTab, func() {
				ui.Column().Style(s.Gap(px(t, sp4))).Children(func() {
					switch a.devTab {
					case 0:
						a.devConnectCard()
						a.devQuickLinks()
						a.integrationList("/developers")
					case 1:
						a.apiSettings()
					default:
						a.toolsBody() // tools_view.go
					}
				})
			})
		})
	})
}

// Developers' snippets (the segmented control's order).
const (
	devAgent = iota // a prompt to paste into a coding agent
	devMCP          // the MCP server's configuration
	devCurl         // a first request with curl
)

// devSnippet is the snippet of the segment chosen, made from the live
// settings, and a line on what to do with it.
func (a *app) devSnippet(which int) (code, how string) {
	e := a.promptEnvOf()
	switch which {
	case devMCP:
		conf := obj{{"mcpServers", obj{{"audiosmith", obj{{"type", "http"}, {"url", e.mcpURL()},
			{"headers", e.headersObj("<your-agent>", "${"+integKeyEnv+"}")}}}}}}
		return jsonText(conf), i18n.T("Add this server to your MCP client's configuration (Claude Desktop, Cursor, any client).")
	case devCurl:
		return devCurlText(e.integEnv), i18n.T("Run it in Terminal: AudioSmith speaks the line with its default voice and saves hello.wav.")
	}
	return agentPrompt("mcp", e), i18n.T("Paste this into your coding agent (Claude Code, Codex, Cursor…): it connects AudioSmith and installs its skill.")
}

// devCurlText is a first request: speech from a line, with curl.
func devCurlText(e integEnv) string {
	var b strings.Builder
	fmt.Fprintf(&b, "curl %s/v1/audio/speech \\\n", e.Base)
	fmt.Fprintf(&b, "  -H \"Content-Type: application/json\" \\\n  -H \"%s: curl\" \\\n", api.HeaderClient)
	if e.auth() {
		fmt.Fprintf(&b, "  -H \"Authorization: Bearer %s\" \\\n", e.keyRef("$"+integKeyEnv))
	}
	fmt.Fprintf(&b, "  -d '{\"input\": %q, \"response_format\": \"wav\"}' \\\n  -o hello.wav", i18n.T("Hello from AudioSmith."))
	return b.String()
}

// devConnectCard is 「接入你的 Agent」: the segments, the snippet with
// Copy, and the API's state.
func (a *app) devConnectCard() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	code, how := a.devSnippet(a.devSeg)
	card().Children(func() {
		ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(px(t, 2)), s.Grow(1), s.MinWidth(px(t, 200))).Children(func() {
				sectionHeading(i18n.T("Connect your agent"))
				caption(i18n.T("AudioSmith serves MCP and a local API on this Mac: agents, scripts and apps speak, transcribe and dub through it.")).Style(s.Wrap(true))
			})
			segmentedFit(usePtr(a, &a.devSeg), i18n.T("Coding agent"), "MCP", "cURL").Label(i18n.T("Connect with"))
		})
		caption(how).Style(s.Wrap(true))
		// The code fills the box; Copy floats in its top right corner
		// (the text keeps clear of it).
		ui.Box().Key("dev-code").Style(s.Radius(px(t, radiusControl)), s.Background(k.Subtle)).Children(func() {
			ui.ScrollView().Key("dev-code-scroll").Style(s.MaxHeight(func() float32 { return max(px(t, 96), min(px(t, 220), c.Size().Get().Height*0.3)) })).Children(func() {
				ui.Text(code).Style(s.Font(monoFont), s.FontSize(px(t, fsCaption)), s.Padding(px(t, sp3), iconSide(t)+px(t, sp3), px(t, sp3), px(t, sp3))).Selectable()

			})
			floatIconButton(icons.Copy, i18n.T("Copy")).Style(s.Position(s.Absolute), s.Top(px(t, 6)), s.Right(px(t, 6))).OnClick(func() {
				defer a.bump()
				c.WriteClipboard(code)
				a.toast(i18n.T("Copied"))
			})
		})
		a.devStatusLine()
	})
}

// devStatusLine is whether a client has called: waiting, or when last.
func (a *app) devStatusLine() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	last := a.apiLastRequest()
	ui.Row().Key("dev-status").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		switch {
		case !a.prefs.API.Enabled:
			statusDot(s.Palette.Warning)
			truncText(i18n.T("The Local API is off: turn it on under Local API.")).Style(s.FontSize(px(t, fsCaption)), s.Grow(1))
			ghostButton(i18n.T("Local API")).OnClick(func() {
				defer a.bump()
				a.navigate("/developers/api")
			})
		case a.apiErr != "":
			statusDot(s.Palette.Danger)
			truncText(a.apiErr).Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger), s.Grow(1))
		case last.IsZero():
			ui.Spinner()
			truncText(i18n.T("Waiting for the first request…")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.Grow(1))
			truncText(a.apiBaseURL()).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.Shrink(1))
		default:
			statusDot(s.Palette.Success)
			// Keep the existing 30 s cadence local to this one label.
			tick := ui.NewSignal(0)
			status := a.shownTime(func() string {
				_ = tick.Get()
				ui.OnCleanup(c.After(30*time.Second, tick.Notify))
				return i18n.T("Last request: %s", a.ago(last))
			})
			truncText(status).Style(s.FontSize(px(t, fsCaption)), s.Grow(1))
			truncText(a.apiBaseURL()).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.Shrink(1))
		}
	})
}

// devQuickLinks are the links under the card.
func (a *app) devQuickLinks() {
	c := ui.Current()
	t := curTheme(c)
	link := func(key string, ic icons.Icon, label string, off bool, go_ func()) {
		secondaryIconButton(ic, label).Label(label).Disabled(off).OnClick(func() {
			defer a.bump()
			go_()
		})
	}
	ui.Row().Key("dev-links").Style(s.Gap(px(t, sp2)), s.Wrap(true)).Children(func() {
		link("dev-link-ref", icons.Programming, i18n.T("API reference"), a.apiPort == 0, func() { a.navigate("/api-reference") })
		link("dev-link-skill", icons.DownloadMinimalistic, i18n.T("Install the skill"), false, func() { a.navigate("/developers/claude-code") })
		link("dev-link-api", icons.Settings, i18n.T("Local API settings"), false, func() { a.navigate("/developers/api") })
	})
}
