package main

// The updater's views (updates.go): the sidebar's "update available" line
// (a button on the rail), the update panel, Settings → Diagnostics and
// about → Software updates, and the changelog's history.

import (
	"fmt"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	akup "github.com/hehehai/actnowkit/updates"

	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// updateLine is the sidebar's line while there is something to do: an
// update to install, its download, the restart to finish it ("" none).
func (a *app) updateLine() string {
	u := a.updates
	if u.mgr == nil || u.st.Release == nil {
		return ""
	}
	switch u.st.Phase {
	case akup.Available:
		return i18n.T("Update available")
	case akup.Downloading:
		return i18n.T("Updating… %s", updatePercent(u.st.Fraction()))
	case akup.Ready:
		return i18n.T("Restart to update")
	}
	return ""
}

// updateEntry is the update line at the sidebar's foot, above Settings: a
// click opens the panel.
func (a *app) updateEntry() {
	c := ui.Current()
	text := a.updateLine()
	if text == "" {
		return
	}
	t := curTheme(c)
	k := tok(t)
	tip := i18n.T("AudioSmith %s is available", a.updates.st.Release.Version)
	b := ghostBase().Style(style.Padding(px(t, 6), px(t, sp2)), style.Gap(px(t, sp2)), style.Justify(style.Start)).Label(text).Tooltip(tip)
	b.Children(func() {
		ui.Icon(icons.DownloadMinimalistic.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(k.AccentInk))
		ui.Text(text).Style(style.TextColor(k.AccentInk), style.FontWeight(500), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
		ui.Box().Style(style.Width(px(t, 7)), style.Height(px(t, 7)), style.Radius(px(t, 4)), style.Background(k.Accent), style.NoShrink(true))
	})
	b.OnClick(func() {
		defer a.bump()
		a.updates.panelOpen = true
	})
}

// updateRailButton is the update line on the rail: the download icon with
// a dot.
func (a *app) updateRailButton() {
	text := a.updateLine()
	if text == "" {
		return
	}
	a.railButton("rail-update", icons.DownloadMinimalistic, text, text, false, "•", func() { a.updates.panelOpen = true })
}

// updatePercent is a fraction as "42%".
func updatePercent(f float64) string { return fmt.Sprintf("%d%%", int(f*100+0.5)) }

// updatePanel is the update panel (a dialog): the version, its notes, and
// what can be done in the phase it is in.
func (a *app) updatePanel() {
	u := a.updates
	openSig := bindPtr(a, &u.panelOpen)
	first := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if first {
			first = false
			return
		}
		if a.syncing {
			return
		}
		if !v && u.panelOpen {
			st := u.st
			u.panelOpen = false
			a.pullPtr(&u.panelOpen)
			if u.mgr != nil && (st.Phase == akup.UpToDate || st.Phase == akup.Failed) {
				u.mgr.Dismiss()
			}
			a.bumpLater()
		}
	})
	dialogFrameDynamic("upd-panel", openSig, func() (string, string) {
		st := u.st
		title, sub := i18n.T("Software update"), ""
		if st.Release != nil {
			title = i18n.T("AudioSmith %s is available", st.Release.Version)
			sub = i18n.T("You have %s", orDash(a.version))
			if !st.Release.Date.IsZero() {
				sub += " · " + i18n.Date(st.Release.Date)
			}
			switch st.Phase {
			case akup.Downloading:
				title = i18n.T("Downloading AudioSmith %s", st.Release.Version)
			case akup.Ready:
				title = i18n.T("AudioSmith %s is installed", st.Release.Version)
			}
		}
		return title, sub
	}, func(t *ui.Theme) float32 { return px(t, 560) }, func() { a.updatePanelBody() }, func() { a.updatePanelFooter() })
}

func (a *app) updatePanelBody() {
	c := ui.Current()
	u := a.updates
	t := curTheme(c)
	k := tok(t)
	st := a.updates.st
	if a.updates.mgr == nil {
		st.Phase = akup.Disabled
	}
	switch st.Phase {
	case akup.Checking, akup.Idle:
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
			ui.Spinner()
			ui.Text(i18n.T("Checking for updates…")).Style(style.TextColor(k.Text2))
		})
		return
	case akup.UpToDate:
		ui.Text(i18n.T("AudioSmith is up to date (%s)", orDash(a.version))).Key("upd-uptodate").Style(style.TextColor(k.Text2))
		return
	case akup.Disabled:
		ui.Text(i18n.T("Development builds and copies built on this Mac don't update themselves; copies from actnow.dev do.")).Style(style.TextColor(k.Text2))
		ui.Link(i18n.T("Download the latest version from actnow.dev"), downloadURL).Style(style.FontSize(px(t, fsCaption)))
		return
	case akup.Failed:
		msg := i18n.T("The update did not install: %s. AudioSmith is unchanged.", updateErrText(st.Err))
		if st.Step == "check" {
			msg = i18n.T("Cannot check for updates: %s", updateErrText(st.Err))
		}
		notice("upd-failed", noticeError, msg, "", nil, nil)
		if st.Release == nil {
			return
		}
	}
	switch st.Phase {
	case akup.Downloading:
		ui.Column().Key("upd-progress").Style(style.Gap(px(t, sp1))).Children(func() {
			ui.ProgressBar(st.Fraction()).Key("upd-bar").Label(i18n.T("Downloading the update"))
			line := i18n.T("Downloading… %s", updatePercent(st.Fraction()))
			if st.Total > 0 {
				line += " · " + humanBytes(st.Downloaded) + " / " + humanBytes(st.Total)
			}
			caption(line)
		})
	case akup.Ready:
		ui.Text(i18n.T("The new version runs once AudioSmith restarts.")).Key("upd-ready").Style(style.TextColor(k.Text2))
	}
	if st.Release == nil {
		return
	}
	if i18n.Locale() != "en" && st.NotesLocale == "en" {
		caption(i18n.T("These notes are not translated yet; here they are in English."))
	}
	notes := st.Notes
	if notes == "" {
		notes = i18n.T("No notes for this version.")
	}
	ui.Column().Key("upd-notes").Style(style.Margin(px(t, sp1), 0, 0)).Children(func() {
		markdown.View(notes, &u.md).Key("upd-md")
	})
}

func (a *app) updatePanelFooter() {
	u := a.updates
	st := u.st
	if u.mgr == nil {
		st.Phase = akup.Disabled
	}
	ui.Spacer()
	switch st.Phase {
	case akup.Available:
		ghostButton(i18n.T("Later")).OnClick(func() {
			defer a.bump()
			u.panelOpen = false
		})
		primaryButton(i18n.T("Download and Install")).OnClick(func() {
			defer a.bump()
			a.installUpdate()
		})
	case akup.Downloading:
		ghostButton(i18n.T("Hide")).OnClick(func() {
			defer a.bump()
			u.panelOpen = false
		})
	case akup.Ready:
		ghostButton(i18n.T("Later")).OnClick(func() {
			defer a.bump()
			u.panelOpen = false
		})
		primaryButton(i18n.T("Restart to Finish the Update")).OnClick(func() {
			defer a.bump()
			a.restartForUpdate()
		})
	case akup.Failed:
		ghostButton(i18n.T("Close")).OnClick(func() {
			defer a.bump()
			u.panelOpen = false
			u.mgr.Dismiss()
		})
		primaryButton(i18n.T("Try again")).OnClick(func() {
			defer a.bump()
			u.mgr.Dismiss()
			a.checkForUpdates()
		})
	default:
		ui.Button(i18n.T("OK")).Key("upd-ok").OnClick(func() {
			defer a.bump()
			u.panelOpen = false
			if u.mgr != nil {
				u.mgr.Dismiss()
			}
		})
	}
}

// softwareUpdateSettings is the Software updates section of Settings →
// Diagnostics and about: when AudioSmith last checked, Check for
// Updates…, checking automatically, installing without asking, the beta
// channel and the changelog. Builds that can't update themselves (built
// on the Mac, ad hoc) say so at the top, with the download page, and show
// the switches off and disabled; Check for Updates… stays: its panel says
// the same and links to the download page (as the app menu's item does).
func (a *app) softwareUpdateSettings() {
	c := ui.Current()
	u := a.updates
	st := u.st
	on := u.enabled()
	settingGroup(i18n.T("Software updates"), func() {
		if !on {
			settingBlock("about-update-off", func() {
				t := curTheme(c)
				caption(i18n.T("This copy was built on this Mac and can't update itself, so the options below are off. Copies downloaded from actnow.dev update themselves.")).Style(style.TextColor(tok(t).Text))
				ui.Link(i18n.T("Download the latest version from actnow.dev"), downloadURL).Style(style.FontSize(px(t, fsCaption)))
			})
		}
		if st.Phase == akup.Ready {
			settingRowNote("about-relaunch", i18n.T("Update installed"), i18n.T("The new version runs once AudioSmith restarts."), func() {
				primaryButton(i18n.T("Restart AudioSmith")).OnClick(func() {
					defer a.bump()
					a.restartForUpdate()
				})
			})
		}
		last := a.prefs.Updates.LastCheck
		if st.CheckedAt.After(last) {
			last = st.CheckedAt
		}
		note := ""
		switch {
		case !on: // the note at the top says why
		case st.Phase == akup.Checking:
			note = i18n.T("Checking for updates…")
		case st.Phase == akup.Available && st.Release != nil:
			note = i18n.T("AudioSmith %s is available", st.Release.Version)
		case last.IsZero():
			note = i18n.T("Not checked yet.")
		default:
			note = i18n.T("Last checked %s.", i18n.DateTime(last))
		}
		settingRowNote("about-update", i18n.T("Check for updates"), note, func() {
			ui.Button(i18n.T("Check for Updates")).Key("about-update").Disabled(st.Phase == akup.Checking).OnClick(func() {
				defer a.bump()
				a.checkForUpdates()
			})
		})
		auto := on && a.prefs.Updates.AutoCheckOn()
		settingRow("about-update-auto", i18n.T("Automatic checks"), i18n.T("Once a day, from actnow.dev; a new version shows at the foot of the sidebar. Nothing about you is sent."), func() {
			ui.Switch(localPtr(&auto), "").Key("about-update-auto").Label(i18n.T("Check for updates automatically")).Disabled(!on).OnChange(func() {
				a.pullPtr(&auto)
				defer a.bump()
				a.setAutoCheck(auto)
			})
		})
		install := on && a.prefs.Updates.AutoCheckOn() && a.prefs.Updates.AutoInstall
		settingRow("about-update-download", i18n.T("Automatic installs"), i18n.T("A new version found by the daily check downloads and installs without asking, and runs the next time you open AudioSmith."), func() {
			instSig := ui.NewSignal(install)
			ui.Switch(instSig, "").Key("about-update-download").Label(i18n.T("Install without asking")).Disabled(!on || !a.prefs.Updates.AutoCheckOn()).OnChange(func() {
				v := instSig.Peek()
				a.updateSettings(func(s *settings.Settings) { s.Updates.AutoInstall = v })
			})
		})
		// The channel (thread #52, updates.go): betas are prereleases, in the
		// website's beta feed.
		beta := on && betaUpdates(a.prefs, a.version)
		info := i18n.T("Betas get new features sooner but may be less stable. Turned off, AudioSmith only updates to releases.")
		if isPrerelease(a.version) {
			info = i18n.T("Betas get new features sooner but may be less stable. This copy is a beta: turned off, AudioSmith never goes back to an older version, and stays on this one until a release newer than it is out.")
		}
		// The info shows under the name, not in ⓘ: it says what turning it
		// off does to a beta copy.
		settingRowNote("about-update-beta", i18n.T("Receive beta updates"), info, func() {
			ui.Switch(localPtr(&beta), "").Key("about-update-beta").Label(i18n.T("Beta updates")).Disabled(!on).OnChange(func() {
				a.pullPtr(&beta)
				defer a.bump()
				a.setBetaUpdates(beta)
			})
		})
		settingRow("about-changelog", i18n.T("Changelog"), i18n.T("What changed in each version, in AudioSmith's language."), func() {
			ui.Button(i18n.T("Show Changelog")).Key("about-changelog").OnClick(func() {
				defer a.bump()
				a.openHistory()
			})
		})
	})
}

// historyDialog is the changelog: every version, newest first, its notes
// in AudioSmith's language (English where one has no translation).
func (a *app) historyDialog() {
	c := ui.Current()
	u := a.updates
	dialogFrameDynamic("upd-history", usePtr(a, &u.historyOpen), func() (string, string) {
		return i18n.T("Changelog"), i18n.T("AudioSmith · %s", i18n.Name(i18n.Locale()))
	}, func(t *ui.Theme) float32 { return px(t, 620) }, func() {
		t := curTheme(c)
		k := tok(t)
		switch {
		case u.histLoading && u.hist == nil:
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text(i18n.T("Loading…")).Style(style.TextColor(k.Text2))
			})
			return
		case u.histErr != "" && u.hist == nil:
			notice("hist-err", noticeError, i18n.T("The changelog could not be read: %s", u.histErr), "", nil, nil)
			ui.Link(i18n.T("Read it on actnow.dev"), releaseNotesURL).Style(style.FontSize(px(t, fsCaption)))
			return
		case u.hist == nil || len(u.hist.Entries) == 0:
			ui.Text(i18n.T("No versions published yet.")).Style(style.TextColor(k.Text2))
			return
		}
		for i, e := range u.hist.Entries {
			if i > 0 {
				ui.Box().Style(style.Height(1), style.Background(k.Line), style.Margin(px(t, sp3), 0))
			}
			ui.Column().Key("hist-" + e.Version).Style(style.Gap(px(t, sp2))).Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(e.Version).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600))
					if e.Date != "" {
						caption(e.Date)
					}
					if e.Channel == "beta" {
						betaBadge()
					}
					if e.Version == a.version {
						tagChip(i18n.T("This version"))
					}
				})
				if i18n.Locale() != "en" && e.Locale == "en" {
					caption(i18n.T("These notes are not translated yet; here they are in English."))
				}
				markdown.View(e.Notes, &u.md).Key("hist-md-" + e.Version)
			})
		}
	}, func() {
		t := curTheme(c)
		ui.Link(i18n.T("On actnow.dev"), releaseNotesURL).Style(style.FontSize(px(t, fsCaption)))
		ui.Spacer()
		ui.Button(i18n.T("Close")).Key("hist-close").OnClick(func() {
			defer a.bump()
			u.historyOpen = false
		})
	})
}
