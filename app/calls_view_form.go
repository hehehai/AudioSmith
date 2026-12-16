package main

// The Calls page's new call form, its examples, and the page's dialogs;
// split from calls_view.go.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/telephony"
)

// newCallForm is the new call.
func (a *app) newCallForm() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	f := &a.callForm
	ui.Column().Key("nc-form").Style(s.Gap(px(t, sp4))).Children(func() {
		sectionHeading(i18n.T("New call"))
		num := a.callNumberField()
		ui.Column().Key("nc-brief-group").Style(s.Gap(px(t, sp2))).Children(func() {
			ui.Field(i18n.T("What should it do?"), func() {
				uiTextArea(usePtr(a, &f.brief)).Placeholder(i18n.T("Book a table for two this Friday at 7 pm under the name Sam. If 7 is taken, anything between 6 and 8 is fine.")).Key("nc-brief").Style(s.Height(px(t, 96))).
					Label(i18n.T("What should it do?"))
			})
			ui.Row().Key("nc-chips").Style(s.Gap(px(t, sp1)), s.Wrap(true)).Children(func() {
				for _, ex := range callExamples() {
					b := chip(ex.title, "", f.brief == ex.brief)
					if f.brief != ex.brief {
						b.Style(s.Background(k.Hover))
					}
					brief := ex.brief
					b.OnClick(func() {
						f.brief = brief
						a.bump()
					})
				}
			})
		})
		a.callVoiceField()
		a.callDisclosureFields()
		mins := make([]string, len(callMinutes))
		for i, n := range callMinutes {
			mins[i] = minutesLabel(n)
		}
		ui.Field(i18n.T("Maximum length"), func() {
			uiSelect(usePtr(a, &f.minutes), mins).Key("nc-minutes").Label(i18n.T("Maximum length")).Style(s.Width(px(t, 140)))
		})
		a.callPlanCard()
		ready, _ := callsReady(a.callChecks())
		problem := a.callFormProblem()
		label := i18n.T("Call")
		if telephony.ValidNumber(num) {
			label = i18n.T("Call %s", num)
		}
		if a.callBusy {
			label = i18n.T("Starting call…")
		}
		ui.Column().Key("nc-submit-group").Style(s.Gap(px(t, sp2))).Children(func() {
			ui.Row().Key("nc-go").Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
				primaryButton(label).Disabled(!ready || problem != "" || a.callBusy).OnClick(func() {
					defer a.bump()
					a.callAsk = true
				})
				if a.callBusy {
					ui.Spinner()
				}
			})
			switch {
			case !ready:
				caption(i18n.T("Finish the setup steps above to place calls."))
			case problem != "":
				caption(problem)
			}
			if a.callErr != "" {
				ui.Text(a.callErr).Key("nc-err").Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger))
			}
		})
	})
}

// callNumberField is the phone number with its hint; it returns the
// number normalized.
func (a *app) callNumberField() string {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	f := &a.callForm
	num := telephony.NormalizeNumber(f.number)
	hint, bad := i18n.T("Include the country code, like +44 for the UK or +86 for China."), false
	switch telephony.CheckNumber(num) {
	case telephony.NumberOK:
		if r := callRegionName(telephony.Region(num)); r != "" {
			hint = i18n.T("Calling %s", r)
		} else {
			hint = ""
		}
	case telephony.NumberNoPlus:
		if len(f.number) > 3 {
			hint, bad = i18n.T("Start with + and the country code, like +1 or +44."), true
		}
	case telephony.NumberBadShape:
		if len(f.number) > 3 {
			hint, bad = i18n.T("That doesn't look like a full international number."), true
		}
	}
	ui.Column().Key("nc-number-group").Style(s.Gap(px(t, sp1))).Children(func() {
		ui.Field(i18n.T("Phone number"), func() {
			uiTextInput(usePtr(a, &f.number)).Placeholder("+1 555 010 0199").Key("nc-number").Label(i18n.T("Phone number"))
		})
		if hint != "" {
			col := k.Text2
			if bad {
				col = s.Palette.Danger
			}
			ui.Text(hint).Key("nc-number-hint").Style(s.FontSize(px(t, fsCaption)), s.TextColor(col))
		}
	})
	return num
}

// callVoiceField is the voice select, or how to get a voice that can call.
func (a *app) callVoiceField() {
	c := ui.Current()
	t := curTheme(c)
	f := &a.callForm
	labels, _ := a.callVoices()
	ui.Field(i18n.T("Voice"), func() {
		if len(labels) == 0 {
			ui.Column().Key("nc-novoice").Style(s.Gap(px(t, sp2))).Children(func() {
				statusMark(icons.DangerTriangle, s.Palette.Warning, i18n.T("No voice can place calls yet."))
				caption(i18n.T("Calls speak only in designed voices, or in your own cloned voice once you record its consent statement.")).Style(s.Wrap(true))
				ui.Row().Style(s.Gap(px(t, sp2))).Children(func() {
					ghostButton(i18n.T("Verify a voice")).OnClick(func() {
						defer a.bump()
						a.navigate("/voices")
					})
					ghostButton(i18n.T("Design a voice")).OnClick(func() {
						defer a.bump()
						a.navigate("/design")
					})
				})
			})
			return
		}
		a.formVoice()
		uiSelect(usePtr(a, &f.voice), labels).Key("nc-voice").Label(i18n.T("Voice")).Style(s.Width(px(t, 300)), s.Shrink(1), s.MinWidth(0))
	})
}

// callDisclosureFields are the AI disclosure switch and its text.
func (a *app) callDisclosureFields() {
	c := ui.Current()
	t := curTheme(c)
	f := &a.callForm
	ui.Column().Key("nc-disclosure-group").Style(s.Gap(px(t, sp2))).Children(func() {
		sectionTitle(i18n.T("What it will say first"))
		settingRow("nc-disclose", i18n.T("AI disclosure"), i18n.T("Plays in full before the conversation starts; it can't be interrupted."), func() {
			ui.Switch(usePtr(a, &f.disclose), "").Key("nc-disclose-switch").Label(i18n.T("AI disclosure"))
		})
		if f.disclose {
			if !f.edited {
				f.disclosure, _ = a.formDisclosure()
			}
			uiTextArea(usePtr(a, &f.disclosure)).Key("nc-disclosure").Style(s.Height(px(t, 56))).Label(i18n.T("What it will say first")).OnChange(func() {
				a.pullPtr(&f.disclosure)
				f.edited = true
			})
		} else {
			ui.Column().Key("nc-nodisclose").Children(func() {
				banner(icons.DangerTriangle, s.Palette.Warning, i18n.T("Without a disclosure the other person may not know they are talking to an AI. In many places telling them is required."), nil)
			})
		}
	})
}

// callPlanCard is the plan preview.
func (a *app) callPlanCard() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	f := &a.callForm
	// The plan.
	fillCard().Style(s.Gap(px(t, sp2)), s.Padding(px(t, sp4))).Children(func() {
		ui.Text(i18n.T("Plan preview")).Style(s.FontWeight(600))
		if b := strings.TrimSpace(f.brief); b != "" {
			ui.Text(b).Style(s.FontSize(px(t, fsCaption)))
		} else {
			caption(i18n.T("Describe the task above and the plan appears here."))
		}
		var rules []string
		if f.disclose {
			rules = append(rules, i18n.T("Opens with the disclosure."))
		}
		rules = append(rules, i18n.T("Says it is an AI if asked, and never claims to be you."),
			i18n.T("Won't share payment details, passwords or ID numbers."),
			i18n.T("Asks you when it is unsure; you can take over at any time."),
			i18n.T("Ends politely, and hangs up after %d min at most.", a.formMinutes()))
		ui.Column().Style(s.Gap(px(t, sp2))).Children(func() {
			for _, r := range rules {
				ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Start)).Children(func() {
					ui.Icon(icons.Check.Linear).Style(s.Width(px(t, 13)), s.Height(px(t, 13)), s.TextColor(k.AccentInk), s.NoShrink(true), s.Margin(px(t, 2), 0, 0))
					ui.Text(r).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.Grow(1), s.MinWidth(0))
				})
			}
		})
	})
}

// callExample is an example task.
type callExample struct{ title, brief string }

func callExamples() []callExample {
	return []callExample{
		{i18n.T("Book a restaurant"), i18n.T("Book a table for two this Friday at 7 pm under the name Sam. If 7 is taken, anything between 6 and 8 is fine. Ask whether they have outdoor seating.")},
		{i18n.T("Reschedule an appointment"), i18n.T("I have an appointment on Tuesday at 10 am under the name Sam. Ask to move it to Thursday morning or Friday afternoon, and confirm the new time.")},
		{i18n.T("Ask opening hours"), i18n.T("Ask what their opening hours are this weekend and whether they are open on the public holiday on Monday.")},
	}
}

// callDialogs are the confirmation and the incoming-calls settings,
// mounted persistently from shell.go so bumps inside them never flicker.
func (a *app) callDialogs() {
	c := ui.Current()
	modalDialog(usePtr(a, &a.callAsk), func(panel ui.Element) {
		panel.Key("calls-confirm")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if !a.callAsk {
				return
			}
			t := c.Theme()
			f := &a.callForm
			num := telephony.NormalizeNumber(f.number)
			voice := strings.SplitN(f.voice, " · ", 2)[0]
			ui.Column().Key("cc").Style(s.Width(px(t, 440)), s.Gap(px(t, 10)), s.Padding(px(t, 18))).Children(func() {
				sectionHeading(i18n.T("Call %s now?", num))
				ui.Text(i18n.T("AudioSmith will call as %s and follow this task for up to %d min:", voice, a.formMinutes()))
				fillCard().Style(s.Padding(px(t, sp3))).Children(func() {
					ui.Text(strings.TrimSpace(f.brief)).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2), s.MaxLines(6), s.Ellipsis("…"))
				})
				ui.Row().Style(s.Gap(px(t, 8))).Children(func() {
					ui.Spacer()
					uiButton(i18n.T("Cancel")).Key("cc-cancel").AutoFocus().OnClick(func() {
						a.callAsk = false
						a.bump()
					})
					primaryButton(i18n.T("Call")).OnClick(func() {
						defer a.bump()
						a.placeCall()
					})
				})
			})
		})
	})
	modalDialog(usePtr(a, &a.callInOpen), func(panel ui.Element) {
		panel.Key("calls-in")
		ui.Dynamic(func() {
			_ = a.rev.Get()
			if !a.callInOpen {
				return
			}
			t := c.Theme()
			ui.Column().Key("ci").Style(s.Width(px(t, 460)), s.Gap(px(t, 10)), s.Padding(px(t, 18))).Children(func() {
				sectionHeading(i18n.T("Incoming calls"))
				caption(i18n.T("Choose what happens when someone calls your Twilio number.")).Style(s.Wrap(true))
				segmentedFit(usePtr(a, &a.callInMode), i18n.T("Greeting"), i18n.T("AI agent")).Label(i18n.T("When someone calls"))
				if a.callInMode == 0 {
					ui.Text(i18n.T("Play your greeting, then hang up.")).Style(s.FontSize(px(t, 12)))
				} else {
					ui.Text(i18n.T("Talk with the caller in your voice, following the brief below.")).Style(s.FontSize(px(t, 12)))
					ui.Field(i18n.T("What the agent should do"), func() {
						uiTextArea(usePtr(a, &a.callInBrief)).
							Placeholder(i18n.T("Take a message: ask who is calling and why, and when to call back.")).Key("ci-brief").Style(s.Height(px(t, 80))).
							Label(i18n.T("What the agent should do"))
					})
				}
				caption(i18n.T("The voice, greeting and disclosure are set in the Twilio setup.")).Style(s.Wrap(true))
				ui.Row().Style(s.Gap(px(t, sp2))).Children(func() {
					ghostButton(i18n.T("Open the setup")).OnClick(func() {
						defer a.bump()
						a.callInOpen = false
						a.navigate("/calls/setup")
					})
					ui.Spacer()
					uiButton(i18n.T("Cancel")).Key("ci-cancel").OnClick(func() {
						a.callInOpen = false
						a.bump()
					})
					primaryButton(i18n.T("Save")).OnClick(func() {
						defer a.bump()
						a.saveInbound()
					})
				})
			})
		})
	})
}
