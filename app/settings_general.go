package main

// The settings sections the shell itself owns (Settings → General,
// Appearance, Models and downloads, Engine, Studio). The other sections
// live with their areas (settings_*.go, dictation_settings.go, …); the
// dialog that shows them is settings_dialog.go.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
	famset "github.com/hehehai/actnowkit/settings"
)

func (a *app) generalSettings() {
	c := ui.Current()
	t := c.Theme()
	settingGroup("", func() {
		settingRow("language", i18n.T("Language"), i18n.T("Following the system uses English if its language is not supported."), func() {
			opts := languageOptions()
			uiSelect(usePtr(a, &a.settingsForm.language), opts).Key("language-select").Label(i18n.T("Language")).Style(style.Width(px(t, 200))).OnChange(func() {
				a.pullPtr(&a.settingsForm.language)
				defer a.bump()
				tag := ""
				if i := slices.Index(opts, a.settingsForm.language); i > 0 {
					tag = i18n.Supported()[i-1]
				}
				a.updateSettings(func(s *settings.Settings) { s.General.Language = tag })
			})
		})
		a.sharedScope(famset.KeyLanguage) // family_shared_view.go: the ActNow family's
		a.windowPresenceSettings()
		a.onboardingRow() // M7a: onboarding.go
		settingRow("intros-reset", i18n.T("Show the feature introductions again"), i18n.T("Dub, Speech to text, Voice isolator, New voice, Stories and Audiobook introduce themselves on the next visit."), func() {
			uiButton(i18n.T("Show again")).Key("intros-reset-btn").Disabled(len(a.prefs.Setup.Intros) == 0).OnClick(func() {
				defer a.bump()
				a.resetIntros() // intro.go
			})
		})
	})
}

func (a *app) windowPresenceSettings() {
	f := &a.settingsForm
	settingRow("show-menu-bar", i18n.T("Show in the menu bar"), i18n.T("Shows the AudioSmith icon in the menu bar for quick access and status."), func() {
		ui.Switch(usePtr(a, &f.showMenuBar), "").Key("show-menu-bar-switch").Label(i18n.T("Show in the menu bar")).OnChange(func() {
			a.pullPtr(&f.showMenuBar)
			defer a.bump()
			hide := !f.showMenuBar
			a.updateSettings(func(s *settings.Settings) { s.General.HideMenuBar = hide })
		})
	})
	settingRow("show-dock", i18n.T("Show icon in Dock"), i18n.T("Turning this off also hides AudioSmith from the ⌘Tab app switcher."), func() {
		ui.Switch(usePtr(a, &f.showDock), "").Key("show-dock-switch").Label(i18n.T("Show icon in Dock")).OnChange(func() {
			a.pullPtr(&f.showDock)
			defer a.bump()
			hide := !f.showDock
			a.updateSettings(func(s *settings.Settings) { s.General.HideDock = hide })
		})
	})
	settingRow("close-tray", i18n.T("Keep running when the window closes"), i18n.T("Closing the window always hides AudioSmith to the background. It also stays running automatically while the local API is on or tasks are in progress."), func() {
		ui.Switch(usePtr(a, &f.closeToTray), "").Key("close-tray-switch").Label(i18n.T("Keep running when the window closes")).OnChange(func() {
			a.pullPtr(&f.closeToTray)
			defer a.bump()
			on := f.closeToTray
			a.updateSettings(func(s *settings.Settings) { s.General.CloseToTray = on })
		})
	})
	if a.prefs.General.HideMenuBar && a.prefs.General.HideDock && a.shouldHideOnClose() {
		settingNote("icons-hidden-note", i18n.T("Both icons are hidden. After closing the window, open AudioSmith again from Finder or Spotlight to bring it back."))
	}
}

func (a *app) appearanceSettings() {
	a.revealAnchor("appearance")
	settingGroup(i18n.T("Appearance"), func() {
		a.colorThemeRow()
		settingRow("theme", i18n.T("Light or dark"), "", func() {
			segmentedStyle(usePtr(a, &a.theme), i18n.T("System"), i18n.T("Light"), i18n.T("Dark")).Key("theme-seg").Label(i18n.T("Light or dark")).OnChange(func() {
				a.pullPtr(&a.theme)
				defer a.bump()
				theme := settings.Themes[a.theme]
				a.followSystem = theme == "system"
				a.updateSettings(func(s *settings.Settings) { s.Appearance.Theme = theme })
			})
		})
		a.followSystemRow()
		settingRow("scale", i18n.T("Interface size"), i18n.T("Scales text and spacing."), func() {
			segmentedStyle(usePtr(a, &a.scale), scaleLabels...).Key("scale-seg").Label(i18n.T("Interface size")).OnChange(func() {
				a.pullPtr(&a.scale)
				defer a.bump()
				scale := settings.Scales[a.scale]
				a.updateSettings(func(s *settings.Settings) { s.Appearance.Scale = scale })
			})
		})
		a.sidebarRow()
		settingRow("motion", i18n.T("Reduce motion"), i18n.T("Pages and panels change without animating. The system's setting is followed too."), func() {
			ui.Switch(usePtr(a, &a.reduceMotion), "").Key("motion-switch").Label(i18n.T("Reduce motion")).OnChange(func() {
				a.pullPtr(&a.reduceMotion)
				defer a.bump()
				on := a.reduceMotion
				a.updateSettings(func(s *settings.Settings) { s.Appearance.ReduceMotion = on })
			})
		})
	})
}

func (a *app) modelSettings() {
	c := ui.Current()
	a.revealAnchor("storage-models")
	t := c.Theme()
	settingGroup(i18n.T("Storage"), func() {
		dir := a.prefs.Models.CacheDir
		shown := dir
		if shown == "" {
			shown = hub.CacheDir()
		}
		settingRowNote("cache-dir", i18n.T("Model folder"), shown, func() {
			uiButton(i18n.T("Choose")).Key("cache-choose").OnClick(func() {
				defer a.bump()
				a.chooseCacheDir()
			})
			uiButton(i18n.T("Use the default")).Key("cache-default").Disabled(dir == "").
				Tooltip(i18n.T("The ActNow model folder in Application Support")).OnClick(func() {
				defer a.bump()
				a.updateSettings(func(s *settings.Settings) { s.Models.CacheDir = "" })
			})
		})
		a.sharedScope(famset.KeyModelsRoot)
	})
	settingGroup(i18n.T("Hugging Face token"), func() {
		hf := hfKeySlot(a.prefs)
		settingRowNote("token", i18n.T("Access token"), orDash(a.currentTokenInfo()), func() {
			if a.keyOffer(hf, true) { // family_keys_view.go: another ActNow app's token
				return
			}
			uiTextInput(usePtr(a, &a.token)).Password(true).Placeholder("hf_…").Key("token-input").Style(style.Width(px(t, 200))).Label(i18n.T("Access token"))
			uiButton(i18n.T("Save")).Key("token-save").Disabled(strings.TrimSpace(a.token) == "").OnClick(func() {
				defer a.bump()
				a.saveToken(a.token)
			})
			uiButton(i18n.T("Remove")).Key("token-remove").Tooltip(i18n.T("Remove the token saved in the Keychain")).OnClick(func() {
				defer a.bump()
				a.saveToken("")
			})
		})
		a.keyNotes(hf, a.token)
		a.keySecurityHelp()
	})
}

// licenceSettings is the foot of Settings → Models & network: the
// model licences accepted, each with Withdraw.
func (a *app) licenceSettings() {
	a.revealAnchor("licences")
	settingGroup(i18n.T("Licences"), func() {
		if len(a.accepted) == 0 {
			settingNote("acc-none", i18n.T("You have not accepted any model licence."))
		}
		for _, acc := range a.accepted {
			who := i18n.T("every model under it")
			if acc.Model != "" {
				who = catalog.Builtin().DisplayName(acc.Model)
				// Both Flash variants share a single repo-scoped licence.
				if ext := aceMusicEntry(); ext.Repo == acc.Model {
					who += " / " + ext.DisplayName()
				}
			}
			note := i18n.T("Accepted for %s on %s", who, i18n.Date(acc.AcceptedAt))
			if acc.Licence == "neutts-open-1.1" {
				note += " · " + i18n.T("Free under $1M/yr revenue")
			}
			settingRowNote("acc-"+acc.Licence+"-"+acc.Model, licenceName(acc.Licence), note, func() {
				if u := modelLicenceURL(acc.Licence); u != "" {
					ui.Link(i18n.T("Read the licence"), u)
				}
				uiButton(i18n.T("Withdraw")).Key("revoke").OnClick(func() {
					defer a.bump()
					a.revokeLicence(acc)
				})
			})
		}
	})
}

// licenceName names a licence id from the catalogue.
func licenceName(id string) string {
	for _, e := range catalog.Builtin().Entries {
		if e.Licence.ID == id {
			return e.Licence.Name
		}
	}
	return id
}

// modelLicenceURL returns the licence URL for id from the catalogue, or "".
func modelLicenceURL(id string) string {
	for _, e := range catalog.Builtin().Entries {
		if e.Licence.ID == id && e.Licence.URL != "" {
			return e.Licence.URL
		}
	}
	return ""
}

func (a *app) engineSettings() {
	c := ui.Current()
	settingGroup(i18n.T("Memory"), func() {
		t := c.Theme()
		settingRow("memory", i18n.T("Memory budget"), i18n.T("How much memory models may take together, in GB; 0 lets AudioSmith decide. Models over it leave memory at once."), func() {
			numberInput(usePtr(a, &a.memoryGB), 0, 512, 1, numOpts{
				Label: i18n.T("Memory budget"),
				Width: px(t, 120),
				OnChange: func(gb float64) {
					a.memoryGB = gb
					a.updateSettings(func(s *settings.Settings) { s.Engine.MemoryBudgetGB = gb })
				},
			}).Key("memory-budget")
		})
		settingRow("unload", i18n.T("Unload idle models"), i18n.T("Frees memory; a model loads again when next used (the first dictation may take about a second longer)."), func() {
			labels, mins := unloadChoices(a.prefs.Models.AutoUnload)
			cur := labels[slices.Index(mins, a.prefs.Models.AutoUnload)]
			uiSelect(localPtr(&cur), labels).Key("unload-select").Label(i18n.T("Unload idle models")).Style(style.Width(px(t, 160))).OnChange(func() {
				a.pullPtr(&cur)
				defer a.bump()
				if i := slices.Index(labels, cur); i >= 0 {
					m := mins[i]
					a.updateSettings(func(s *settings.Settings) { s.Models.AutoUnload = m })
				}
			})
		})
	})
}

// unloadMinutes are the idle limits offered, in minutes (#109); 0 = never.
var unloadMinutes = []int{5, 15, 30, 60, 0}

// unloadChoices labels the idle limits offered, with cur among them (a
// limit set before the choices, or through the API, keeps its own).
func unloadChoices(cur int) (labels []string, mins []int) {
	mins = slices.Clone(unloadMinutes)
	if !slices.Contains(mins, cur) {
		i := slices.IndexFunc(mins, func(m int) bool { return m == 0 || m > cur })
		mins = slices.Insert(mins, i, cur)
	}
	for _, m := range mins {
		if m == 0 {
			labels = append(labels, i18n.T("Never"))
			continue
		}
		labels = append(labels, i18n.T("After %d minutes", m))
	}
	return labels, mins
}

func (a *app) studioSettings() {
	c := ui.Current()
	t := c.Theme()
	settingGroup("", func() {
		settingRow("default-model", i18n.T("Default model"), i18n.T("The model the Studio starts with. Choosing another one in the Studio changes it too."), func() {
			cur, _ := catalog.Builtin().ByLabel(a.defaultModel)
			modelSelect("default-model-select", cur, catalog.Builtin().ForTask(catalog.TaskTTS), i18n.T("Default model"), px(t, 300), func(e catalog.Entry) {
				a.defaultModel = e.Label
				id := e.ID
				a.updateSettings(func(s *settings.Settings) { s.Studio.Model = id })
				a.bump()
			})
		})
		settingRow("autoplay", i18n.T("Play each take when it is ready"), "", func() {
			ui.Switch(usePtr(a, &a.autoplaySetting), "").Key("autoplay-switch").Label(i18n.T("Play each take when it is ready")).OnChange(func() {
				a.pullPtr(&a.autoplaySetting)
				defer a.bump()
				on := a.autoplaySetting
				a.updateSettings(func(s *settings.Settings) { s.Studio.Autoplay = on })
			})
		})
		a.historySettings() // M1-G: history cap (takes_view.go)
	})
}
