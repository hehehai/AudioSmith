package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
	"github.com/hehehai/AudioSmith/internal/telephony"
)

// twilioPage is /calls/setup (and /integrations/twilio): the guided setup.
func (a *app) twilioPage() {
	c := ui.Current()
	t := c.Theme()
	if !a.tw.autoChecked && a.tw.account == nil && a.prefs.Calls.AccountSID != "" && a.callHasTok {
		a.tw.autoChecked = true // once per run: the account's name and type
		a.checkTwilioAccount()
	}
	checks := a.callChecks()
	ready, _ := callsReady(checks)
	pageHeaderBar(pageHead{title: i18n.T("Twilio setup"), parent: pageTitle("/calls"), up: "/calls", tools: func(bool) {
		status, col := i18n.T("Not set up"), tok(t).G[5]
		switch {
		case ready && a.callGWAddr != "":
			status, col = i18n.T("Live"), style.Palette.Success
		case a.prefs.Calls.Enabled && a.callGWAddr == "":
			status, col = i18n.T("Not listening"), style.Palette.Danger
		case ready:
			status, col = i18n.T("Ready"), tok(t).Accent
		}
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center), style.NoShrink(true), style.Margin(0, px(t, sp2), 0, 0)).Children(func() {
			statusDot(col)
			caption(status).Style(style.SingleLine(true))
		})
		if a.prefs.Calls.Enabled {
			ghostButton(i18n.T("Turn off calls")).Label(i18n.T("Turn off calls")).OnClick(func() {
				defer a.bump()
				a.setCallsOn(false)
			})
		} else {
			primaryButton(i18n.T("Turn on calls")).Label(i18n.T("Turn on calls")).Disabled(a.prefs.Calls.AccountSID == "" || !a.callHasTok).OnClick(func() {
				defer a.bump()
				a.setCallsOn(true)
			})
		}
		iconButton(icons.PhoneCallingRounded, i18n.T("Open Calls")).OnClick(func() {
			defer a.bump()
			a.navigate("/calls")
		})
	}})
	wide := false
	if b := a.twPageH.Bounds(); b.W > 0 {
		wide = b.W/px(t, 1) >= 1040
	}
	scrollView(a, "tw-scroll").Ref(&a.twPageH).Style(style.Grow(1)).Children(func() {
		body := func() {
			ui.Column().Key("tw-steps").Style(style.Gap(px(t, sp3)), style.Grow(1), style.MinWidth(0)).Children(func() {
				caption(i18n.T("Let an AI agent place and answer phone calls with your Twilio number. Twilio reaches AudioSmith through a tunnel you run; calls are off until you turn them on.")).Style(style.Wrap(true))
				a.twStepAccount()
				a.twStepTunnel()
				a.twStepNumber()
				a.twStepBehaviour()
			})
		}
		rail := func() {
			ui.Column().Key("tw-rail").Style(style.Gap(px(t, sp3)), style.Width(px(t, 320)), style.NoShrink(true)).Children(func() {
				a.twChecklist(checks)
				a.twTest()
				a.twLog()
				a.twHow()
			})
		}
		if wide {
			ui.Row().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), style.Gap(px(t, sp5)), style.Align(style.Start)).Children(func() { body(); rail() })
		} else {
			ui.Column().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), style.Gap(px(t, sp5))).Children(func() {
				body()
				ui.Column().Style(style.Gap(px(t, sp3))).Children(func() {
					a.twChecklist(checks)
					a.twTest()
					a.twLog()
					a.twHow()
				})
			})
		}
	})
}

// twCard is a step's frame: its number, title and state.
func twCard(key string, n int, title string, done bool, fn func()) {
	c := ui.Current()
	t := curTheme(c)
	card().Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			sectionHeading(itoa(n) + " · " + title).Style(style.Grow(1))
			if done {
				statusMark(icons.CheckCircle, style.Palette.Success, i18n.T("Done"))
			} else {
				caption(i18n.T("To do")).Style(style.SingleLine(true))
			}
		})
		fn()
	})
}

// twCode is a copyable command or URL.
func (a *app) twCode(key, code string) {
	c := ui.Current()
	t := curTheme(c)
	ui.Row().Key(key).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(px(t, 6), px(t, 6), px(t, 6), px(t, sp3)), style.Radius(px(t, radiusControl)), style.Background(tok(t).Subtle)).Children(func() {
		ui.Text(code).Style(style.Font(monoFont), style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0)).Selectable()
		iconButton(icons.Copy, i18n.T("Copy")).OnClick(func() {
			defer a.bump()
			c.WriteClipboard(code)
			a.toast(i18n.T("Copied"))
		})
	})
}

func (a *app) twStepAccount() {
	c := ui.Current()
	t := curTheme(c)
	w := &a.tw
	cfg := a.prefs.Calls
	saved := telephony.ValidAccountSID(cfg.AccountSID) && a.callHasTok
	twCard("tw-account", 1, i18n.T("Twilio account"), saved && w.accountErr == "", func() {
		if saved && !w.replacing {
			ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
				line := i18n.T("Account %s", cfg.AccountSID[:8]+"…")
				if w.account != nil {
					line += " · " + w.account.Name
					if w.account.Type == "Trial" {
						line += " · " + i18n.T("trial")
					}
				}
				ui.Text(line).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if w.checking {
					ui.Spinner()
				}
				iconButton(icons.Refresh, i18n.T("Check")).Disabled(w.checking).OnClick(func() {
					defer a.bump()
					a.checkTwilioAccount()
				})
				ghostButton(i18n.T("Replace")).OnClick(func() {
					defer a.bump()
					w.replacing, w.sid, w.token = true, cfg.AccountSID, ""
				})
				iconButton(icons.TrashBinMinimalistic, i18n.T("Remove")).OnClick(func() {
					defer a.bump()
					a.removeTwilioAccount()
				})
			})
			if w.account != nil && w.account.Type == "Trial" {
				banner(icons.DangerTriangle, style.Palette.Warning, i18n.T("Trial accounts can only call numbers verified in the Twilio Console, and callers first hear Twilio's trial message (press a key to continue)."), nil)
			}
		} else {
			ui.Text(i18n.T("Find both on the Twilio Console's home page, under Account Info.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			ui.Field(i18n.T("Account SID"), func() {
				ui.TextInput(usePtr(a, &w.sid)).Placeholder("AC…").Key("tw-sid").Label(i18n.T("Account SID")).Style(style.Font(monoFont))
			})
			ui.Field(i18n.T("Auth token"), func() {
				ui.TextInput(usePtr(a, &w.token)).Password(true).Key("tw-token").Label(i18n.T("Auth token"))
			})
			ui.Text(i18n.T("The token is kept in your Mac's Keychain. It is never shown again or exported.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			ui.Row().Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
				ui.Button(i18n.T("Save and check")).Key("tw-save").Disabled(w.checking || strings.TrimSpace(w.sid) == "").OnClick(func() {
					defer a.bump()
					a.saveTwilioAccount()
				})
				if w.replacing {
					ghostButton(i18n.T("Cancel")).OnClick(func() {
						w.replacing, w.accountErr = false, ""
						a.bump()
					})
				}
				if w.checking {
					ui.Spinner()
				}
			})
		}
		if w.accountErr != "" {
			ui.Text(w.accountErr).Key("tw-account-err").Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
		}
	})
}

func (a *app) twStepTunnel() {
	c := ui.Current()
	t := curTheme(c)
	w := &a.tw
	cfg := a.prefs.Calls
	twCard("tw-tunnel", 2, i18n.T("Public tunnel"), cfg.Public() != "" && w.tunnel == "ok", func() {
		ui.Text(i18n.T("Twilio needs a public https address. A tunnel gives your Mac one and forwards it to AudioSmith's call gateway — a separate port that serves only Twilio, never the Local API.")).
			Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		ui.Row().Children(func() {
			segmentedStyle(usePtr(a, &w.tool), "cloudflared", "ngrok").Key("tw-tool").Label(i18n.T("Tunnel"))
		})
		install, run := tunnelCommands(w.tool, cfg.Port())
		ui.Text(i18n.T("Install it (Homebrew):")).Style(style.FontSize(px(t, 12)))
		a.twCode("tw-install", install)
		ui.Text(i18n.T("Run it, and keep it running while calls are on:")).Style(style.FontSize(px(t, 12)))
		a.twCode("tw-run", run)
		if w.tool == 1 {
			ui.Text(i18n.T("ngrok asks you to sign up and add its authtoken once.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		} else {
			ui.Text(i18n.T("cloudflared prints an address ending in trycloudflare.com; it changes each time the tunnel starts.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		}
		ui.Field(i18n.T("Public tunnel URL"), func() {
			ui.TextInput(usePtr(a, &w.publicURL)).Placeholder("https://example.trycloudflare.com").Key("tw-url").Label(i18n.T("Public tunnel URL")).Style(style.Font(monoFont))
		})
		ui.Row().Style(style.Gap(px(t, sp3)), style.Align(style.End), style.Wrap(true)).Children(func() {
			ui.Field(i18n.T("Gateway port"), func() {
				numberInput(usePtr(a, &w.port), 1024, 65535, 1, numOpts{Label: i18n.T("Gateway port")})
			})
			ui.Column().Style(style.Grow(1), style.Basis(px(t, 200)), style.MinWidth(0)).Children(func() {
				ui.Checkbox(usePtr(a, &w.all), i18n.T("Listen on every interface (a tunnel on another machine)")).Key("tw-all")
			})
		})
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Button(i18n.T("Save")).Key("tw-url-save").OnClick(func() {
				defer a.bump()
				a.saveTunnel()
			})
			ghostButton(i18n.T("Check")).Disabled(w.tunnel == "checking").OnClick(func() {
				defer a.bump()
				a.checkTunnel()
			})
			switch {
			case w.tunnel == "checking":
				ui.Spinner()
			case !cfg.Enabled:
				ui.Text(i18n.T("The gateway starts when you turn on calls.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			case a.callGWAddr != "":
				ui.Text(i18n.T("Listening on %s", a.callGWAddr)).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			case a.callGWErr != "":
				ui.Text(a.callGWErr).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
			}
		})
		if w.urlErr != "" {
			ui.Text(w.urlErr).Key("tw-url-err").Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
		}
		if w.tunnelMsg != "" {
			col := style.Palette.Danger
			if w.tunnel == "ok" {
				col = style.Palette.Success
			}
			ui.Text(w.tunnelMsg).Key("tw-tunnel-msg").Style(style.FontSize(px(t, 12)), style.TextColor(col))
		}
		ui.Text(i18n.T("Anyone who learns the address can send requests to the gateway; it answers only requests signed with your auth token, and streams only with single-use tokens.")).
			Style(style.FontSize(px(t, 11)), style.TextColor(style.Palette.TextMuted))
	})
}

func (a *app) twStepNumber() {
	c := ui.Current()
	t := curTheme(c)
	w := &a.tw
	cfg := a.prefs.Calls
	twCard("tw-number", 3, i18n.T("Phone number"), cfg.Number != "" && cfg.Verified != 0, func() {
		if cfg.Public() == "" {
			ui.Text(i18n.T("Set the public tunnel first.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
			return
		}
		if cfg.Number != "" {
			ui.Text(i18n.T("Calls come from %s.", cfg.Number)).Style(style.FontWeight(style.Bold))
		}
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			labels := make([]string, len(w.numbers))
			for i, n := range w.numbers {
				labels[i] = numberLabel(n)
			}
			if len(labels) > 0 {
				if w.numberSel == "" {
					w.numberSel = labels[0]
					for i, n := range w.numbers {
						if n.Number == cfg.Number {
							w.numberSel = labels[i]
						}
					}
				}
				ui.Select(usePtr(a, &w.numberSel), labels).Key("tw-numbers").Label(i18n.T("Your Twilio number")).Style(style.Width(px(t, 300)), style.Shrink(1), style.MinWidth(px(t, 160)))
				ui.Button(i18n.T("Use this number")).Key("tw-use").Disabled(w.hooking).OnClick(func() {
					defer a.bump()
					a.useTwilioNumber()
				})
			}
			ghostIconButton(icons.Refresh, i18n.T("Load my numbers")).Label(i18n.T("Load my numbers")).Disabled(w.listing || !a.callHasTok).OnClick(func() {
				defer a.bump()
				a.loadTwilioNumbers()
			})
			if w.listing || w.hooking {
				ui.Spinner()
			}
		})
		if w.numbersErr != "" {
			ui.Text(w.numbersErr).Key("tw-numbers-err").Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
		}
		if w.hookMsg != "" {
			col := style.Palette.Success
			if w.hookErr {
				col = style.Palette.Danger
			}
			ui.Text(w.hookMsg).Key("tw-hook-msg").Style(style.FontSize(px(t, 12)), style.TextColor(col))
		}
		ui.Text(i18n.T("Choosing a number sets its voice webhook for you. To set it by hand: Twilio Console → Phone Numbers → Active numbers → the number → Voice Configuration → \"A call comes in\": Webhook, HTTP POST, this URL:")).
			Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		a.twCode("tw-voice-url", telephony.VoiceURL(cfg.Public()))
		if cfg.Verified != 0 {
			ui.Text(i18n.T("Twilio reached AudioSmith with a signed request on %s.", i18n.DateTime(time.Unix(cfg.Verified, 0)))).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Success))
		} else {
			ui.Text(i18n.T("This step is done once a request signed by Twilio arrives: call your number, or place a call.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		}
	})
}

func (a *app) twStepBehaviour() {
	c := ui.Current()
	t := curTheme(c)
	w := &a.tw
	cfg := a.prefs.Calls
	voiceOK := cfg.Voice != "" && a.findVoice(cfg.Voice) != nil
	twCard("tw-behaviour", 4, i18n.T("Voice and behaviour"), voiceOK, func() {
		labels, _ := a.callVoices()
		ui.Field(i18n.T("Voice"), func() {
			if len(labels) == 0 {
				statusMark(icons.DangerTriangle, style.Palette.Warning, i18n.T("No voice can place calls yet."))
				return
			}
			if w.voice == "" {
				w.voice = labels[0]
			}
			ui.Select(usePtr(a, &w.voice), labels).Key("tw-voice").Label(i18n.T("Voice")).Style(style.Width(px(t, 300)), style.Shrink(1), style.MinWidth(0))
		})
		ui.Text(i18n.T("Calls speak only in designed voices, or in your own cloned voice once you record its consent statement.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		ml, _ := callModelOptions()
		ui.Field(i18n.T("Speech model"), func() {
			ui.Select(usePtr(a, &w.model), ml).Key("tw-model").Label(i18n.T("Speech model")).Style(style.Width(px(t, 300)), style.Shrink(1), style.MinWidth(0))
		})
		ui.Field(i18n.T("Your name"), func() {
			ui.TextInput(usePtr(a, &w.userName)).Placeholder(i18n.T("Sam")).Key("tw-name").Label(i18n.T("Your name")).Style(style.Width(px(t, 240)))
		})
		ui.Field(i18n.T("AI disclosure"), func() {
			ui.TextArea(usePtr(a, &w.disclosure)).Placeholder(callDisclosureDefault(w.record)).Key("tw-disclosure").Style(style.Height(px(t, 56))).Label(i18n.T("AI disclosure"))
		})
		ui.Text(i18n.T("Said first on every outgoing call. {name} becomes your name (or the voice's). Leave it empty for the default.")).Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.TextMuted))
		ui.Field(i18n.T("When someone calls"), func() {
			ui.Row().Children(func() {
				segmentedStyle(usePtr(a, &w.inbound), i18n.T("Play greeting"), i18n.T("AI agent")).Key("tw-inbound").Label(i18n.T("When someone calls"))
			})
		})
		if w.inbound == 0 {
			ui.Field(i18n.T("Greeting"), func() {
				ui.TextArea(usePtr(a, &w.greeting)).Placeholder(i18n.T("Sam can't take your call right now. Please call back later.")).Key("tw-greeting").Style(style.Height(px(t, 64))).Label(i18n.T("Greeting"))
			})
			n := utf8.RuneCountInString(w.greeting)
			col := style.Palette.TextMuted
			if n > settings.MaxGreeting {
				col = style.Palette.Danger
			}
			ui.Text(i18n.T("%d of %d characters", n, settings.MaxGreeting)).Style(style.FontSize(px(t, 11)), style.TextColor(col))
		} else {
			ui.Field(i18n.T("What the agent should do"), func() {
				ui.TextArea(usePtr(a, &w.brief)).Placeholder(i18n.T("Take a message: ask who is calling and why, and when to call back.")).Key("tw-brief").Style(style.Height(px(t, 64))).Label(i18n.T("What the agent should do"))
			})
		}
		settingRow("tw-record", i18n.T("Record calls"), i18n.T("Keeps a stereo recording of each call (the caller left, the agent right), only when the disclosure says the call may be recorded. Recording laws differ by place."), func() {
			ui.Switch(usePtr(a, &w.record), "").Key("tw-record-switch").Label(i18n.T("Record calls"))
		})
		if w.record && strings.TrimSpace(w.disclosure) != "" && !callMentionsRecording(w.disclosure) {
			ui.Column().Key("tw-record-warn").Children(func() {
				banner(icons.DangerTriangle, style.Palette.Warning, i18n.T("Your disclosure does not say the call is recorded, so calls won't be."), nil)
			})
		}
		ui.Text(i18n.T("You are responsible for following the laws on automated calls, AI disclosure and recording where you and the people you call are.")).
			Style(style.FontSize(px(t, 11)), style.TextColor(style.Palette.TextMuted))
		ui.Row().Children(func() {
			ui.Button(i18n.T("Save")).Key("tw-behaviour-save").OnClick(func() {
				defer a.bump()
				a.saveTwilioBehaviour()
			})
		})
	})
}

// twChecklist is the rail's readiness list.
func (a *app) twChecklist(checks []callCheck) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	fillCard().Style(style.Gap(px(t, sp1))).Children(func() {
		_, n := callsReady(checks)
		ui.Row().Style(style.Gap(px(t, sp2))).Children(func() {
			ui.Text(i18n.T("Readiness")).Style(style.FontWeight(600), style.Grow(1))
			caption(i18n.T("%d of %d ready", n, len(checks))).Style(style.SingleLine(true))
		})
		for _, ck := range checks {
			b := ui.ButtonBase().Key("twck-"+ck.id).Style(style.Padding(px(t, 4)), style.Radius(px(t, radiusTag))).Label(ck.title)
			b.Style(style.Hover(style.Background(k.Hover)))
			b.Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Grow(1), style.MinWidth(0)).Children(func() {
					ui.Column().Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
						if ck.ok {
							ui.Icon(icons.CheckCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Success))
						} else {
							statusDot(k.G[5])
						}
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						ui.Text(ck.title).Style(style.FontSize(px(t, fsCaption)))
						ui.Text(ck.detail).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.MaxLines(2), style.Ellipsis("…"))
					})
				})
			})
			if !ck.ok && ck.fix != "/calls/setup" {
				fix := ck.fix
				b.OnClick(func() {
					defer a.bump()
					a.navigate(fix)
				})
			}
		}
	})
}

// twTest is the phone-quality preview.
func (a *app) twTest() {
	c := ui.Current()
	t := curTheme(c)
	w := &a.tw
	fillCard().Style(style.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
			ui.Text(i18n.T("Test")).Style(style.FontWeight(600), style.Grow(1))
			infoTip(i18n.T("Hear the greeting (or a sample line) in the chosen voice as a phone carries it: 8 kHz μ-law. Nothing is sent to Twilio."))
		})
		labels, _ := a.callVoices()
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			label, ic := i18n.T("Play phone-quality preview"), icons.Play
			if a.pl.Playing("phone-preview") {
				label, ic = i18n.T("Stop"), icons.Pause
			}
			secondaryIconButton(ic, label).Label(label).Disabled(len(labels) == 0 || w.previewBusy).OnClick(func() {
				defer a.bump()
				if a.pl.Playing("phone-preview") {
					a.pl.Toggle("phone-preview", w.previewPath)
				} else {
					a.previewPhone()
				}
			})
			if w.previewBusy {
				ui.Spinner()
			}
		})
		if w.previewErr != "" {
			ui.Text(w.previewErr).Key("tw-preview-err").Style(style.FontSize(px(t, 12)), style.TextColor(style.Palette.Danger))
		}
	})
}

// twLog is the gateway's recent requests.
func (a *app) twLog() {
	c := ui.Current()
	t := curTheme(c)
	fillCard().Style(style.Gap(px(t, sp1))).Children(func() {
		live, max := a.callSvc.Running()
		ui.Row().Style(style.Gap(px(t, sp2))).Children(func() {
			ui.Text(i18n.T("Recent requests")).Style(style.FontWeight(600), style.Grow(1))
			ui.Text(i18n.T("%d of %d lines in use", live, max)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(tok(t).Text3), style.SingleLine(true))
		})
		log := a.callSvc.GatewayLog()
		if len(log) == 0 {
			caption(i18n.T("Nothing yet."))
			return
		}
		for i, e := range log {
			if i >= 12 {
				break
			}
			sid := e.CallSID
			if len(sid) > 12 {
				sid = sid[:6] + "…" + sid[len(sid)-4:]
			}
			col := style.Palette.Text
			if strings.HasPrefix(e.Event, "invalid") || e.Event == telephony.RejectAccount || e.Event == telephony.RejectLimit || e.Event == "no_voice" {
				col = style.Palette.Danger
			}
			ui.Text(e.At.Format("15:04:05")+" · "+firstOf(sid, "—")+" · "+gatewayEventText(e.Event)).Key(i).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(col), style.SingleLine(true), style.Ellipsis("…"))
		}
	})
}

// twHow explains the call path and its safeguards.
func (a *app) twHow() {
	c := ui.Current()
	t := curTheme(c)
	collapsible(i18n.T("How it works"), usePtr(a, &a.tw.howOpen), nil, func() {
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			ui.Text(i18n.T("Twilio → your tunnel → call gateway (%s) → AudioSmith", a.prefs.Calls.GatewayAddr())).Style(style.FontSize(px(t, fsCaption)), style.Font(monoFont))
			for _, s := range []string{
				i18n.T("Every webhook must carry Twilio's signature for your auth token."),
				i18n.T("Audio streams need a single-use token that expires after a minute."),
				i18n.T("The gateway is its own port: it serves only Twilio, never the Local API."),
				i18n.T("The auth token stays in the Keychain."),
				i18n.T("Speech recognition, the voice and (with a local model) the conversation run on this Mac."),
			} {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Start)).Children(func() {
					ui.Icon(icons.ShieldCheck.Linear).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(tok(t).Text2), style.NoShrink(true), style.Margin(px(t, 2), 0, 0))
					ui.Text(s).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.Grow(1), style.MinWidth(0))
				})
			}
		})
	})
}
