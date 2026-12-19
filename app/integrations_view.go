package main

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// apiStatusLine says whether the Local API runs, with a link to its settings.
func (a *app) apiStatusLine() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("api-line").Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(px(t, 6), px(t, 6), px(t, 6), px(t, sp3)), style.Radius(px(t, radiusControl)), style.Background(k.Subtle)).Children(func() {
		switch {
		case !a.prefs.API.Enabled:
			statusDot(style.Palette.Warning)
			ui.Text(i18n.T("The Local API is off: these setups work once it runs.")).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0))
		case a.apiErr != "":
			statusDot(style.Palette.Danger)
			ui.Text(a.apiErr).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0))
		default:
			statusDot(style.Palette.Success)
			truncText(i18n.T("Local API at %s", a.apiBaseURL())).Style(style.FontSize(px(t, fsCaption)), style.Grow(1))
		}
	})
}

// integrationDetail is Developers → one integration (/developers/{slug}):
// what it is, its setup prompt and skill (agents), and the setup's blocks.
// The back breadcrumb ("Developers / <Name>") lives in developersPage's
// fixed pageHeaderBar.
func (a *app) integrationDetail(slug string) {
	c := ui.Current()
	t := curTheme(c)
	in, ok := integrationBySlug(slug)
	ui.Column().Style(style.Gap(px(t, sp4))).Children(func() {
		if !ok {
			emptyState(icons.Magnifer, i18n.T("No matches"), "", nil)
			return
		}
		ui.Text(integAbout(in.Slug))
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			ui.Icon(icons.SquareArrowRightUp.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(tok(t).Text2))
			ui.Link(in.URL, in.URL).Key("integ-site").Style(style.FontSize(px(t, fsCaption)))
		})
		a.apiStatusLine()
		if isMCPAgent(in.Slug) {
			a.agentStatusPill(in.Slug)
		}
		if a.apiHasKey && a.apiSrv != nil && a.apiSrv.Key() != "" {
			settingRow("integ-key", i18n.T("Put my API key in the setups"), i18n.T("Off: setups read it from the AUDIOSMITH_API_KEY environment variable when a key is required. Anyone who sees a setup with the key can use AudioSmith."), func() {
				ui.Switch(usePtr(a, &a.apiForm.keyIncl), "").Key("integ-key-switch").Label(i18n.T("Put my API key in the setups"))
			})
		}
		blocks := func() {
			for i, blk := range in.Blocks(a.integEnvOf()) {
				a.codeBlock(in.Slug+"-"+itoa(i), blk)
			}
		}
		if _, ok := promptAgents[in.Slug]; ok { // thread #33: the agent setup prompt, the manual setup folded below it
			a.agentPromptCard(in)
			a.agentSkillCard(in) // thread #34
			collapsible(i18n.T("Manual setup"), usePtr(a, &a.integManual), nil, blocks)
		} else {
			blocks()
		}
		if slices.Contains(in.Caps, "MCP server") {
			ui.Column().Key("integ-voices").Children(func() {
				banner(icons.UserSpeakRounded, tok(t).Text2, i18n.T("Give each agent its own voice under Local API, on the list of integrations."), func() {
					ghostButton(i18n.T("Open")).OnClick(func() {
						defer a.bump()
						a.navigate("/developers/api")
					})
				})
			})
		}
	})
}

// codeBlock shows a setup block: its title and hint, the code, Copy and
// Save….
func (a *app) codeBlock(key string, blk integBlock) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Key("block-" + key).Style(style.Gap(px(t, 6))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			ui.Text(blk.Title).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0))
			if blk.Hint != "" {
				infoTip(blk.Hint)
			}
		})
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Start), style.Padding(px(t, sp3), px(t, 6), px(t, sp3), px(t, sp3)), style.Radius(px(t, radiusControl)), style.Background(tok(t).Subtle)).Children(func() {
			ui.Text(blk.Code).Style(style.Font(monoFont), style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0)).Selectable()
			if blk.File != "" {
				iconButton(icons.Export, i18n.T("Save")).OnClick(func() {
					defer a.bump()
					a.saveBlock(blk)
				})
			}
			iconButton(icons.Copy, i18n.T("Copy")).OnClick(func() {
				defer a.bump()
				c.WriteClipboard(blk.Code)
				a.toast(i18n.T("Copied"))
			})
		})
	})
}

// agentPromptCard is the agent setup prompt of a page (thread #33): what
// it does, the text, Copy prompt and Save as .txt….
func (a *app) agentPromptCard(in integration) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := a.promptEnvOf()
	text := agentPrompt(in.Slug, p)
	name := promptAgents[in.Slug].Name
	if promptAgents[in.Slug].Client == "" {
		name = i18n.T("your agent")
	}
	card().Children(func() {
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			sectionHeading(i18n.T("Agent setup prompt"))
			caption(i18n.T("Copy this text and paste it into %s: it checks that AudioSmith runs, adds AudioSmith's MCP server to its configuration, installs AudioSmith's skill, tests it and tells you what it changed. Nothing to set up by hand.", name)).Style(style.Wrap(true))
		})
		note := func(ic icons.Icon, col style.Color, s string) {
			ui.Row().Key("integ-prompt-key").Style(style.Gap(px(t, 6)), style.Align(style.Start)).Children(func() {
				ui.Icon(ic.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(col), style.NoShrink(true), style.Margin(px(t, 1), 0, 0, 0))
				ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.Grow(1), style.MinWidth(0))
			})
		}
		switch p.keyMode() {
		case keyIncluded:
			note(icons.DangerTriangle, k.Warning, i18n.T("The prompt contains your API key: paste it only into an agent you trust."))
		case keyKeychain:
			note(icons.ShieldCheck, k.Text2, i18n.T("AudioSmith requires its key: the agent reads it from the Keychain (macOS may ask you to allow it) and keeps it out of shared files."))
		}
		// The actions above the text, so that they show without scrolling
		// in a small window.
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			copyL := i18n.T("Copy prompt")
			primaryIconButton(icons.Copy, copyL).Label(copyL).OnClick(func() {
				defer a.bump()
				c.WriteClipboard(text)
				a.toast(i18n.T("Copied: paste it into %s", name))
			})
			save := i18n.T("Save as .txt")
			secondaryIconButton(icons.Export, save).Label(save).OnClick(func() {
				defer a.bump()
				a.saveBlock(integBlock{Code: text, File: agentPromptFile(in.Slug)})
			})
		})
		ui.ScrollView().Key("integ-prompt-text").Style(style.MaxHeight(func() float32 { return max(px(t, 120), min(px(t, 240), c.Size().Get().Height*0.35)) }), style.Radius(px(t, radiusControl)), style.Background(k.Subtle)).Children(func() {
			ui.Text(text).Style(style.Font(monoFont), style.FontSize(px(t, fsCaption)), style.Padding(px(t, sp3))).Selectable()
		})
	})
}

// integSaveDir is where tests save blocks (no save panel).
var integSaveDir string

// saveBlock writes a block to a file.
func (a *app) saveBlock(blk integBlock) {
	if a.win == nil {
		if integSaveDir != "" {
			if err := saveSnippet(filepath.Join(integSaveDir, blk.File), blk.Code); err != nil {
				a.toastWarn(i18n.T("Could not save: %v", err))
				return
			}
			a.toast(i18n.T("Saved"))
		}
		return
	}
	a.saveFile(mygo.SaveDialogOptions{Title: i18n.T("Save"), DefaultPath: blk.File}, func(path string) {
		a.async(func() {
			err := saveSnippet(path, blk.Code)
			a.post(func() {
				if err != nil {
					a.toastWarn(i18n.T("Could not save: %v", err))
					return
				}
				a.toast(i18n.T("Saved"))
			})
		})
	})
}

// agentStatusTag renders the compact status indicator shown on the right of
// an MCP agent row in integrationList.
func (a *app) agentStatusTag(slug string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	st := a.agentStatusOf(slug)
	row := ui.Row().Key("status-"+slug).Style(style.Gap(px(t, 6)), style.Align(style.Center), style.NoShrink(true))
	switch {
	case st.connected:
		label := i18n.T("Connected")
		if slug == "mcp" && st.connCount > 1 {
			label = i18n.T("Connected · %d", st.connCount)
		}
		row.Children(func() {
			statusDot(style.Palette.Success)
			ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Success), style.FontWeight(500), style.SingleLine(true))
		})
	case !st.lastSeen.IsZero():
		row.Tooltip(i18n.T("Last request: %s", a.ago(st.lastSeen)))
		row.Children(func() {
			statusDot(style.Palette.Success.Alpha(0.65))
			ui.Text(i18n.T("Configured")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true))
		})
	case st.configured:
		row.Children(func() {
			statusDot(style.Palette.Success.Alpha(0.6))
			ui.Text(i18n.T("Configured")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true))
		})
	case st.skillInstalled:
		row.Children(func() {
			ui.Text(i18n.T("Skill only")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true))
		})
	default:
		row.Children(func() {
			ui.Text(i18n.T("Not configured")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.SingleLine(true))
		})
	}
}

// agentStatusPill renders the connection and configuration status capsule on
// an MCP agent's detail page, with last request time and a Refresh button.
func (a *app) agentStatusPill(slug string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	st := a.agentStatusOf(slug)
	var dot style.Color
	var label string
	labelColor := k.Text
	switch {
	case st.connected:
		dot = style.Palette.Success
		labelColor = style.Palette.Success
		label = i18n.T("Connected")
		if slug == "mcp" && st.connCount > 1 {
			label = i18n.T("Connected · %d", st.connCount)
		}
	case st.configured || !st.lastSeen.IsZero():
		dot = style.Palette.Success.Alpha(0.6)
		label = i18n.T("Configured, waiting for connection")
	case st.skillInstalled:
		dot = k.Text3
		labelColor = k.Text2
		label = i18n.T("Skill installed, MCP not configured")
	default:
		dot = k.Text3
		labelColor = k.Text2
		label = i18n.T("Not configured")
	}
	ui.Row().Key("agent-status-pill").Style(
		style.Gap(px(t, sp2)),
		style.Align(style.Center),
		style.Padding(px(t, 6), px(t, 6), px(t, 6), px(t, sp3)),
		style.Radius(px(t, radiusControl)),
		style.Background(k.Subtle),
	).Children(func() {
		statusDot(dot)
		truncText(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(labelColor), style.FontWeight(500), style.Grow(1))
		if !st.lastSeen.IsZero() {
			truncText(i18n.T("Last request: %s", a.ago(st.lastSeen))).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.NoShrink(true))
		}
		iconButton(icons.Refresh, i18n.T("Refresh")).Key("agent-status-refresh").OnClick(func() {
			defer a.bump()
			a.refreshIntegStatus(true)
		})
	})
}

// integrationList lists the apps and agents; a click opens the setup of
// one at base/{slug} (Settings → Integrations, or Developers).
func (a *app) integrationList(base string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	settingGroup(i18n.T("Apps and agents"), func() {
		for _, in := range integrations {
			title := integTitle(in)
			caps := make([]string, len(in.Caps))
			for i, cp := range in.Caps {
				caps[i] = integCaption(cp)
			}
			settingBlock("integ-"+in.Slug, func() {
				b := ui.ButtonBase().Key("open").Style(style.Gap(px(t, sp3)), style.Align(style.Center), style.Padding(px(t, 2), 0), style.Radius(px(t, radiusControl))).Label(title).Tooltip(strings.Join(caps, " · "))
				b.Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, 2))).Children(func() {
						ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
							ui.Text(title).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
							tagChip(integCaption(in.Kind))
						})
						caption(integAbout(in.Slug)).Style(style.MaxLines(2), style.Ellipsis("…"))
					})
					if isMCPAgent(in.Slug) {
						a.agentStatusTag(in.Slug)
					}
					ui.Icon(icons.AltArrowRight.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.Text3), style.NoShrink(true))
				})
				slug := in.Slug
				b.OnClick(func() {
					defer a.bump()
					if slug == "twilio" { // M6b: its setup is the Calls page's
						a.navigate("/calls/setup")
						return
					}
					a.navigate(base + "/" + slug)
				})
			})
		}
	})
}
