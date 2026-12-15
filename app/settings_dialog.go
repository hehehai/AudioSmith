package main

// The settings dialog (0.3, ⌘,): its column of sections, the router of
// its sections (settingsSection), and the rows and titles every section
// is built of (settingRow, settingRowNote, sectionTitle). The settings
// service wiring is shell_settings.go.

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// settingsIcon is a settings section's icon.
func settingsSectionIcon(id string) icons.Icon {
	switch id {
	case "general":
		return icons.Settings
	case "appearance":
		return icons.Pallete2
	case "models":
		return icons.CloudDownload
	case "integrations":
		return icons.PlugCircle
	case "advanced":
		return icons.Database
	case "about":
		return icons.InfoCircle
	case "studio":
		return icons.Soundwave
	case "engine":
		return icons.CpuBolt
	case "logs":
		return icons.ClipboardList
	case "pronunciation":
		return icons.TextSquare
	case "dictation":
		return icons.Microphone3
	case "writing":
		return icons.PenNewRound
	case "permissions":
		return icons.LockKeyholeMinimalistic
	case "dubbing":
		return icons.VideoFramePlayHorizontal
	case "api":
		return icons.Programming
	case "audio-tools":
		return icons.CaseRound
	case "network":
		return icons.WiFiRouterMinimalistic
	case "privacy":
		return icons.ShieldCheck
	case "storage":
		return icons.Database
	case "usage":
		return icons.Chart2
	case "feedback":
		return icons.ChatRoundDots
	}
	return icons.InfoCircle
}

// settingsDot: a section has news (Feedback: a reply not read).
func (a *app) settingsDot(id string) bool {
	return id == "feedback" && a.fbUnread() > 0
}

// openSettings shows the settings dialog at a section's path ("/models").
// The sections that are part of another now (settingsAliases: Appearance
// in General, Engine and Network in Models & network…) open that one.
func (a *app) openSettings(sub string) {
	id, rest, _ := strings.Cut(strings.TrimPrefix(sub, "/"), "/")
	if to, ok := settingsAliases[id]; ok {
		a.settingsReveal = id // the section scrolls to the part that was it
		sub = "/" + to
		if rest != "" {
			sub += "/" + rest
		}
	}
	changed := a.setRouter.Path() != sub
	switch {
	case changed && a.settingsOpen:
		a.setRouter.stage(sub, false) // a section from another: 设置 ‹ › go back to it
	case changed:
		a.setRouter.stage(sub, true)
	}
	if a.settingsReveal == "" && (!a.settingsOpen || changed) {
		if st := a.settingsScroll[sub]; st != nil {
			st.ScrollTo(0, 0)
		}
	}
	if (!a.settingsOpen || changed) && strings.HasPrefix(sub, "/models") {
		a.refreshModels() // the models read the disk again, as their page did
	}
	a.settingsOpen = true
	a.bump()
}

// revealAnchor marks where a part of a section that was a section of its
// own begins: opened by its old path, the section scrolls to it.
func (a *app) revealAnchor(id string) {
	c := ui.Current()
	t := c.Theme()
	// Height 0, and the section's gap above it taken back: the part keeps
	// one gap above it, as any group (thread #96).
	anchor := ui.Box().Key("reveal-"+id).Style(style.Height(0), style.NoShrink(true), style.Margin(-px(t, settingsGap), 0, 0, 0))
	if a.revealAnchors == nil {
		a.revealAnchors = map[string]ui.Element{}
	}
	a.revealAnchors[id] = anchor
	if a.settingsReveal != id {
		return
	}
	a.settingsReveal = ""
	anchor.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
	c.After(time.Millisecond, func() {
		if el, ok := a.revealAnchors[id]; ok {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: style.Start})
		}
	})
}

// shownPath is the path of what shows: the settings dialog's section
// ("/settings/models") while it is open, else the page's.
func (a *app) shownPath() string {
	if a.settingsOpen {
		return "/settings" + ui.Untrack(a.setRouter.Path)
	}
	return ui.Untrack(a.router.Path)
}

// Settings' size, DIPs at 100 % (the ActNow family's window spec): at
// most settingsW × settingsH (less in a smaller window: the dialog keeps a
// margin, and its sections scroll), the sections' column settingsNavW (at
// most 0.3 of the dialog).
const (
	settingsW    = 800
	settingsNavW = 200
	settingsHMax = 620
	// settingsGap is the gap between a section's groups.
	settingsGap = sp5
)

// settingsH is the height Settings takes at most: settingsHMax (tests
// that look at whole sections in a tall window raise it).
var settingsH float32 = settingsHMax

// settingsDialog is Settings (⌘,): a dialog over the page, its sections
// in a column on the left, each a column of groups (settingGroup).
// syncLastSettings remembers the section the dialog's history went to
// (‹ ›), as navigate does.
func (a *app) syncLastSettings() {
	sec := strings.TrimPrefix(a.setRouter.Path(), "/")
	if sec, _, _ = strings.Cut(sec, "/"); sec != "" {
		a.lastSettings = sec
	}
}

func (a *app) settingsDialog() {
	c := ui.Current()
	winSize := c.Size()
	openSig := usePtr(a, &a.settingsOpen)
	ui.Watch(openSig.Get, func(open, _ bool) {
		if !open && len(a.otherShown) > 0 {
			a.forgetOtherShown() // family_shared.go: "… uses a different …" says it once
		}
	})
	modalDialogBase(openSig, func(backdrop, panel ui.Element) {
		panel.Key("settings-dialog").Style(
			style.Dynamic(func() style.Attr {
				t := c.Theme()
				k := tok(t)
				sz := winSize.Get()
				margin := px(t, sp6)
				dw := min(sz.Width-2*margin, px(t, settingsW))
				dh := min(sz.Height-2*margin, px(t, settingsH))
				return style.Of(
					style.Width(dw),
					style.Height(dh),
					style.Radius(px(t, radiusDialog)),
					style.Background(k.Bg),
					style.Overflow(style.Clip),
					style.Shadow(style.BoxShadow{X: 0, Y: 16, Blur: 48, Spread: 0, Color: style.RGBA(0, 0, 0, 0.28)}),
				)
			}),
			modalMotion(),
		).Label(i18n.T("Settings"))
		ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch)).Children(func() {
			ui.Column().Style(
				style.NoShrink(true),
				style.Dynamic(func() style.Attr {
					t := c.Theme()
					sz := winSize.Get()
					margin := px(t, sp6)
					dw := min(sz.Width-2*margin, px(t, settingsW))
					return style.Of(
						style.Width(min(px(t, settingsNavW), dw*0.3)),
						style.Background(tok(t).Sidebar),
					)
				}),
			).Children(func() {
				ui.Dynamic(func() {
					if a.uiCtx != c {
						return
					}
					_ = a.rev.Get()
					t := c.Theme()
					ui.Row().Style(style.Height(px(t, 52)), style.NoShrink(true), style.Align(style.Center), style.Gap(px(t, sp1)), style.Padding(0, px(t, sp2), 0, px(t, sp4))).Children(func() {
						ui.Text(i18n.T("Settings")).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
						ui.Row().Key("settings-history").Style(style.Gap(px(t, 2)), style.NoShrink(true)).Children(func() {
							iconButton(icons.AltArrowLeft, tip(i18n.X("window history", "Back"), "⌘[")).Key("set-back").Disabled(func() bool { return !a.setRouter.CanGoBack() }).OnClick(func() {
								a.setRouter.Back()
								a.syncLastSettings()
								a.bump()
							})
							iconButton(icons.AltArrowRight, tip(i18n.X("window history", "Forward"), "⌘]")).Key("set-fwd").Disabled(func() bool { return !a.setRouter.CanGoForward() }).OnClick(func() {
								a.setRouter.Forward()
								a.syncLastSettings()
								a.bump()
							})
						})
					})
				})
				scrollView(a, "settings-nav").Style(style.Grow(1)).Children(func() {
					ui.Dynamic(func() {
						if a.uiCtx != c {
							return
						}
						_ = a.rev.Get()
						a.settingsNavItems()
					})
				})
			})
			ui.Box().Style(style.Width(1), style.Dynamic(func() style.Attr { return style.Background(tok(c.Theme()).Line) }))
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				a.setRouter.View(func(r *ui.Route) {
					active := ui.NewMemo(func() bool { return a.setRouter.active(r) })
					ui.Dynamic(func() {
						if a.uiCtx != c || !active.Get() {
							return
						}
						_ = a.rev.Get()
						t := c.Theme()
						title := ""
						for _, s := range settingsSections() {
							if r.Match("/" + s.id) {
								title = s.title
							}
						}
						r.Title(title)
						ui.Row().Style(style.Height(px(t, 52)), style.NoShrink(true), style.Align(style.Center), style.Padding(0, px(t, sp3), 0, px(t, sp6)), style.Gap(px(t, sp2))).Children(func() {
							ui.Text(title).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
							iconButton(icons.Close, i18n.T("Close")).Key("set-close").OnClick(func() {
								a.settingsOpen = false
								openSig.Set(false)
								a.bump()
							})
						})
					})
					body := func() {
						ui.Dynamic(func() {
							if a.uiCtx != c || !active.Get() {
								return
							}
							_ = a.rev.Get()
							t := c.Theme()
							sz := winSize.Get()
							margin := px(t, sp6)
							dw := min(sz.Width-2*margin, px(t, settingsW))
							a.sectionW = dw - min(px(t, settingsNavW), dw*0.3) - 1 - px(t, 2*sp6)
							a.sectionH = min(sz.Height-2*margin, px(t, settingsH)) - px(t, 52)
							defer func() { a.sectionW = 0 }()
							a.settingsSection(r)
						})
					}
					if r.Match("/logs") {
						ui.Column().Style(
							style.Grow(1), style.MinHeight(0),
							style.Dynamic(func() style.Attr {
								t := c.Theme()
								return style.Of(style.Gap(px(t, sp3)), style.Padding(px(t, sp1), px(t, sp6), px(t, sp6)))
							}),
						).Children(body)
						return
					}
					if a.settingsScroll == nil {
						a.settingsScroll = map[string]*ui.ScrollState{}
					}
					scKey := r.Path()
					sc := a.settingsScroll[scKey]
					if sc == nil {
						sc = ui.NewScrollState()
						a.settingsScroll[scKey] = sc
					}
					ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).TrackScroll(sc).Children(func() {
						ui.Column().Style(
							style.Dynamic(func() style.Attr {
								t := c.Theme()
								return style.Of(style.Padding(px(t, sp1), px(t, sp6), px(t, sp6)), style.Gap(px(t, settingsGap)))
							}),
						).Children(body)
					})
				}).Style(style.Grow(1), style.MinHeight(0))
			})
		})
	})
}

// settingsNavItems builds the left-column section buttons of Settings.
func (a *app) settingsNavItems() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Column().Style(style.Padding(0, px(t, sp2), px(t, sp2)), style.Gap(px(t, 2))).Children(func() {
		cur := strings.TrimPrefix(ui.Untrack(a.setRouter.Path), "/")
		cur, _, _ = strings.Cut(cur, "/")
		for _, sec := range settingsSections() {
			s := sec
			sel := cur == s.id
			b := ui.ButtonBase().Key("settings-"+s.id).Style(
				style.Padding(px(t, 6), px(t, sp2)),
				style.Gap(px(t, sp2)),
				style.Radius(px(t, radiusControl)),
				style.Justify(style.Start),
				style.Hover(style.Background(k.Hover)),
			).Label(s.title).Checked(sel)
			if sel {
				b.Style(style.Background(k.Pressed), style.Hover(style.Background(k.Pressed)))
			}
			b.Children(func() {
				col := k.Text2
				if sel {
					col = k.Text
				}
				ui.Icon(settingsSectionIcon(s.id).Get(sel)).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(col))
				txt := ui.Text(s.title).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
				if sel {
					txt.Style(style.FontWeight(600))
				} else {
					txt.Style(style.TextColor(k.G[8]))
				}
				if a.settingsDot(s.id) {
					statusDot(k.Accent).Tooltip(i18n.T("New reply"))
				}
			})
			b.OnClick(func() {
				defer a.bump()
				a.navigate("/settings/" + s.id)
			})
		}
	})
}

// settingsSection builds the section of the settings dialog r shows:
// each a column of groups (settingGroup), several of them made of what
// were sections of their own.
func (a *app) settingsSection(r *ui.Route) {
	section := func(id string, build ...func()) bool {
		if !r.Match("/"+id) && !r.Match("/"+id+"/{rest}") {
			return false
		}
		for _, s := range settingsSections() {
			if s.id == id {
				r.Title(s.title)
			}
		}
		a.lastSettings = id
		for _, b := range build {
			b()
		}
		return true
	}
	switch {
	case section("general", a.generalSettings, a.appearanceSettings):
	case section("studio", a.studioSettings, a.pronunciationSettings): // M1-G: pronunciation_settings.go
	case a.dubSettingsRoute(r): // M4: Settings → Dubbing (dub_pages.go, thread #19)
	// M2 (thread #17).
	case section("dictation", a.dictationSettings, a.permissionsSettings):
	case section("writing", a.writingSettings):
	case section("integrations", a.integrationsSettings): // M5: settings_integrations.go
	// M7a (thread #22): settings_*.go.
	case section("audio-tools", a.audioToolsSettings):
	case section("models", a.modelsList, a.networkSettings, a.modelSettings, a.engineSettings, a.licenceSettings):
	case section("engine", a.engineSettingsSection): // engine_view.go (0.5 F1: the Engine page)
	case section("logs", a.logsSettings): // shell_logs.go (0.5 F1: the Logs page)
	case section("privacy", a.privacySettings):
	case section("advanced", a.storageSettings, a.usageSettings, a.diagnosticsSettings):
	case section("feedback", a.feedbackSection): // feedback_view.go (thread #84)
	case section("about", a.aboutSettings):
	default:
		ui.Text(i18n.T("There is no page at %s.", a.shownPath())).Style(style.TextColor(style.Palette.TextMuted))
	}
}

// settingRow is a setting: its name, what it does (desc, "" for none)
// and its control on the right. In a group (settingGroup: Settings) the
// line shows under the name; elsewhere (a page's form, a dialog) it is a
// ⓘ beside it (formRow in ui_layout.go).
func settingRow(key, title, desc string, control func()) {
	if settingDepth == 0 {
		formRow(key, title, desc, control)
		return
	}
	groupRow(key, title, desc, style.Color{}, false, control)
}

// settingRowNote is a setting whose line is a state to read at once (a
// path, what is missing, a version): it shows under the name, and can be
// selected to copy.
func settingRowNote(key, title, note string, control func()) {
	c := ui.Current()
	if settingDepth > 0 {
		groupRow(key, title, note, style.Color{}, true, control)
		return
	}
	t := c.Theme()
	ui.Row().Key(key).Style(style.Wrap(true), style.GapX(px(t, sp4)), style.GapY(px(t, 6)), style.Align(style.Center), style.MinHeight(px(t, 32))).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(px(t, 200)), style.MinWidth(px(t, 140)), style.Gap(px(t, 2))).Children(func() {
			ui.Text(title)
			if note != "" {
				caption(note).Selectable()
			}
		})
		ui.Row().Style(style.Wrap(true), style.Gap(px(t, sp2)), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(control)
	})
}

// sectionTitle heads a group of settings.
func sectionTitle(title string) {
	c := ui.Current()
	t := c.Theme()
	sectionTitleText(title).Style(style.Margin(px(t, sp2), 0, 0, 0))
}

func sectionTitleText(title string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	return ui.Text(title).Style(style.FontSize(px(t, fsCaption)), style.FontWeight(600), style.TextColor(tok(t).Text2))
}
