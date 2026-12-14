package main

// The Calls page's open call: its timeline, the live controls, the
// details, the transcript and what happened after; split from
// calls_view.go.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/telephony"
)

// callView shows the selected call: live controls while it runs, the
// summary after.
func (a *app) callView() {
	c := ui.Current()
	t := curTheme(c)
	call := a.callFull[a.callSel]
	if call == nil {
		emptyState(icons.PhoneCallingRounded, i18n.T("Choose a call, or place a new one."), "", nil)
		return
	}
	ui.Row().Key("cv-head").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		dir := i18n.T("Outgoing")
		if call.Direction == services.CallInbound {
			dir = i18n.T("Incoming")
		}
		ui.Text(telephony.MaskNumber(call.Number)).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		tagChip(dir)
		a.callBadge(call.Phase, call.Outcome)
		ui.Spacer()
		if call.Live() {
			recordButton(i18n.T("Hang up")).OnClick(func() {
				defer a.bump()
				a.hangupCall(call.ID)
			})
		}
	})
	a.callTimeline(call)
	if call.Live() {
		a.callLiveControls(call)
	}
	if call.Error != "" {
		ui.Text(call.Error).Key("cv-err").Style(style.TextColor(style.Palette.Danger))
	}
	a.callDetails(call)
	a.callTranscript(call)
	if !call.Live() {
		a.callAfter(call)
	}
}

// callTimeline is Dialing → Ringing → In call → Ended.
func (a *app) callTimeline(call *services.Call) {
	c := ui.Current()
	t := curTheme(c)
	steps := []string{services.CallDialing, services.CallRinging, services.CallLive, services.CallEnded}
	cur := 0
	switch call.Phase {
	case services.CallRinging:
		cur = 1
	case services.CallLive:
		cur = 2
	case services.CallEnded, services.CallFailed:
		cur = 3
	}
	k := tok(t)
	ui.Row().Key("cv-steps").Style(style.Gap(px(t, 6)), style.Align(style.Center), style.Wrap(true)).Children(func() {
		for i, s := range steps {
			if i > 0 {
				ui.Box().Style(style.Width(px(t, 20)), style.Height(1), style.Background(k.Line))
			}
			label := callPhaseText(s)
			if i == 3 && call.Phase == services.CallFailed {
				label = callPhaseText(services.CallFailed)
			}
			ui.Row().Style(style.Gap(px(t, 4)), style.Align(style.Center)).Children(func() {
				col := k.Text3
				switch {
				case i < cur, i == cur && i == 3 && call.Phase != services.CallFailed:
					col = k.Text2
					ui.Icon(icons.CheckCircle.Linear()).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(style.Palette.Success))
				case i == cur && i == 3:
					col = style.Palette.Danger
					ui.Icon(icons.CloseCircle.Linear()).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(style.Palette.Danger))
				case i == cur:
					col = k.Text
					statusDot(k.Accent)
				default:
					statusDot(k.G[5])
				}
				tx := ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(col), style.SingleLine(true))
				if i == cur {
					tx.Style(style.FontWeight(600))
				}
			})
		}
	})
}

// callLiveControls: the agent's state, the clock, take-over and Say.
func (a *app) callLiveControls(call *services.Call) {
	c := ui.Current()
	t := curTheme(c)
	fillCard().Style(style.Gap(px(t, sp2)), style.Padding(px(t, sp3), px(t, sp4))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			if call.Phase == services.CallLive && call.State != "" {
				col := tok(t).Accent
				if call.State == telephony.StateSpeaking {
					col = style.Palette.Success
				}
				statusDot(col)
				ui.Text(callStateText(call.State)).Style(style.FontWeight(600))
			}
			ui.Spacer()
			if !call.Answered.IsZero() {
				ui.Text(callClock(time.Since(call.Answered))+" / "+callClock(time.Duration(call.MaxMinutes)*time.Minute)).
					Style(style.Font(monoFont), style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2))
			}
		})
		if call.Phase != services.CallLive {
			return
		}
		on := call.Takeover
		settingRow("cv-takeover", i18n.T("Take over"), i18n.T("Pause the agent and type what to say; the caller is still transcribed."), func() {
			ui.Switch(usePtr(a, &on), "").Key("cv-takeover-switch").Label(i18n.T("Take over")).OnChange(func() {
				a.pullPtr(&on)
				defer a.bump()
				a.takeoverCall(call.ID, on)
			})
		})
		if call.Takeover {
			ui.Row().Key("cv-say").Style(style.Gap(px(t, 8)), style.Align(style.Center)).Children(func() {
				cid := call.ID
				say := func() {
					if strings.TrimSpace(a.callSay) != "" {
						a.sayInCall(cid)
						a.bump()
					}
				}
				ui.TextInput(usePtr(a, &a.callSay)).Placeholder(i18n.T("What to say next")).OnSubmit(say).Key("cv-say-text").Label(i18n.T("What to say next")).Style(style.Grow(1)).AutoFocus()
				ui.Button(i18n.T("Say")).Key("cv-say-go").Disabled(strings.TrimSpace(a.callSay) == "").OnClick(say)
			})
		}
	})
}

// callDetails are the call's fields.
func (a *app) callDetails(call *services.Call) {
	c := ui.Current()
	t := curTheme(c)
	row := func(k, label, value string) {
		if value == "" {
			return
		}
		ui.Row().Key("cvd-" + k).Style(style.Gap(px(t, sp3))).Children(func() {
			ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.Width(px(t, 90)), style.NoShrink(true))
			ui.Text(value).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0)).Selectable()
		})
	}
	ui.Column().Key("cv-details").Style(style.Gap(px(t, 4))).Children(func() {
		voice := call.VoiceName
		if call.Model != "" {
			voice += " · " + modelName(call.Model)
		}
		row("voice", i18n.T("Voice"), voice)
		row("when", i18n.T("When"), i18n.DateTime(call.Created))
		if call.Duration > 0 {
			row("dur", i18n.T("Duration"), callClock(time.Duration(call.Duration*float64(time.Second))))
		}
		task := call.Brief
		if call.Mode == telephony.ModeGreeting {
			task = i18n.T("Greeting only")
		}
		row("brief", i18n.T("Task"), task)
		row("disc", i18n.T("Said first"), call.Disclosure)
	})
}

// callTranscript shows the conversation as bubbles.
func (a *app) callTranscript(call *services.Call) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	sectionTitle(i18n.T("Transcript"))
	if len(call.Transcript) == 0 {
		msg := i18n.T("No transcript for this call.")
		if call.Live() {
			msg = i18n.T("The transcript appears here once the call is answered.")
		}
		caption(msg)
		return
	}
	ui.Column().Key("cv-transcript").Style(style.Gap(px(t, 8))).Children(func() {
		for i, l := range call.Transcript {
			if l.Text == "" {
				continue
			}
			mine := l.Speaker != telephony.SpeakerCaller
			who := i18n.T("Them")
			bg := k.Subtle
			switch l.Speaker {
			case telephony.SpeakerAgent:
				who, bg = "AudioSmith", k.AccentSoft
			case telephony.SpeakerUser:
				who, bg = i18n.T("You"), k.Pressed
			}
			ui.Row().Key(i).Children(func() {
				if mine {
					ui.Spacer()
				}
				ui.Column().Style(style.Gap(px(t, 2)), style.Padding(px(t, sp2), px(t, sp3)), style.Radius(px(t, radiusCard)), style.Background(bg), style.MaxWidth(px(t, 460)), style.Shrink(1), style.MinWidth(0)).Children(func() {
					head := who + " · " + callClock(l.At)
					ui.Text(head).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2))
					text := l.Text
					if l.Interrupted {
						text += " —"
					}
					tx := ui.Text(text).Selectable()
					if l.Interrupted {
						tx.Style(style.TextColor(k.Text2))
					}
				})
				if !mine {
					ui.Spacer()
				}
			})
		}
	})
}

// callAfter is the summary and the actions of an ended call.
func (a *app) callAfter(call *services.Call) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	card().Style(style.Gap(px(t, sp2))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			sectionHeading(i18n.T("Summary")).Style(style.Grow(1))
			a.callBadge(call.Phase, call.Outcome)
		})
		if call.Summary != "" {
			ui.Text(call.Summary).Selectable()
		} else {
			caption(i18n.T("The summary appears here when it is ready."))
		}
		if call.Note != "" && call.Note != call.Summary {
			caption(i18n.T("Agent's note: %s", call.Note)).Style(style.Wrap(true))
		}
		if s := callLatencyText(call.Turns); s != "" {
			ui.Text(s).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
		}
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			if call.Direction == services.CallOutbound {
				secondaryIconButton(icons.PhoneCallingRounded, i18n.T("Call again")).Label(i18n.T("Call again")).OnClick(func() {
					defer a.bump()
					a.callAgain(call)
				})
			}
			iconButton(icons.Copy, i18n.T("Copy summary")).Disabled(call.Summary == "").OnClick(func() {
				defer a.bump()
				c.WriteClipboard(call.Summary)
				a.toast(i18n.T("Copied"))
			})
			if p := a.callSvc.RecordingPath(*call); p != "" {
				label, ic := i18n.T("Play recording"), icons.Play
				if a.pl.Playing("call-rec:" + call.ID) {
					label, ic = i18n.T("Stop"), icons.Pause
				}
				iconButton(ic, label).OnClick(func() {
					defer a.bump()
					if err := a.pl.Toggle("call-rec:"+call.ID, p); err != nil {
						a.toastWarn(i18n.T("Could not play: %v", err))
					}
				})
			}
			ui.Spacer()
			iconButton(icons.TrashBinMinimalistic, i18n.T("Delete")).OnClick(func() {
				defer a.bump()
				a.deleteCall(call.ID)
			})
		})
	})
}

// callLatencyText sums up the turns' latency (for tuning).
func callLatencyText(turns []telephony.TurnLatency) string {
	if len(turns) == 0 {
		return ""
	}
	var total, stt, llm, tts time.Duration
	for _, x := range turns {
		total += x.Total
		stt += x.STT
		llm += x.LLMFirst
		tts += x.TTSFirst
	}
	n := time.Duration(len(turns))
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f s", (d / n).Seconds()) }
	return i18n.T("Average response %s (listening %s, thinking %s, voice %s) over %d turns", ms(total), ms(stt), ms(llm), ms(tts), len(turns))
}
