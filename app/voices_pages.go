package main

// The voice pages in the shell (0.5 F1): Voices (/voices) is one page
// with two tabs, Discover (/voices/discover, the gallery's view) and Mine
// (/voices/mine, My voices' view); New voice (/voices/new) offers its two
// flows as cards, Quick clone (/voices/new/clone) and Design a voice
// (/voices/new/design), guided flows (clone_view.go, design_view.go; 0.5
// F4). Voices' host gives the tabs' headers the page's title and the
// tabs (headerHost, ui_layout.go). The old paths (/gallery,
// /voices, /clone, /design) go here (routeAlias, shell_routes.go).

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// voicesTabs are the Voices page's tabs' paths, in order.
var voicesTabs = []string{"discover", "mine"}

// voicesTabPath is the tab the Voices page opens at from the sidebar: the
// one shown last in this session; at first Mine when the user has saved
// voices, Discover otherwise.
func (a *app) voicesTabPath() string {
	switch {
	case a.voicesTab != "":
		return a.voicesTab
	case len(a.voices) > 0:
		return "mine"
	}
	return "discover"
}

// voicesRoute builds the voice area's page for r and reports whether it
// was one.
func (a *app) voicesRoute(r *ui.Route) bool {
	switch {
	case r.Match("/voices/discover"):
		r.Title(i18n.X("nav", "Voices") + " · " + i18n.T("Discover"))
		a.voicesTabbed("discover", a.galleryPage)
	case r.Match("/voices/mine"):
		r.Title(i18n.X("nav", "Voices") + " · " + i18n.T("Mine"))
		a.voicesTabbed("mine", a.voicesPage)
	case r.Match("/voices/new"):
		r.Title(i18n.T("New voice"))
		a.newVoicePage()
	case r.Match("/voices/new/clone"):
		r.Title(i18n.T("Quick clone"))
		a.clonePage()
	case r.Match("/voices/new/design"):
		r.Title(i18n.T("Design a voice"))
		a.designPage()
	default:
		return false
	}
	return true
}

// voicePageTitle translates the titles of the area's pages.
func voicePageTitle(path string) (string, bool) {
	switch path {
	case "/voices":
		return i18n.X("nav", "Voices"), true
	case "/voices/new":
		return i18n.T("New voice"), true
	}
	return "", false
}

// voicesTabbed shows a tab's view under the Voices page's header: its
// title "Voices", and the tabs (发现 | 我的) in the header row, after the
// count.
func (a *app) voicesTabbed(tab string, view func()) {
	a.voicesTab = tab
	sel := 0
	if tab == "mine" {
		sel = 1
	}
	headerHost.title = i18n.X("nav", "Voices")
	headerHost.inline = func() {
		// A segmented control, not underlined tabs (user, 10-31).
		selSig := ui.NewSignal(sel)
		tabs := headerFit(segmentedTabs("voices-tab", selSig, i18n.T("Discover"), i18n.T("Mine"))).Label(i18n.X("nav", "Voices")).Style(s.NoShrink(true))
		tabs.OnChange(func() {
			a.navigate("/voices/" + voicesTabs[selSig.Peek()])
		})
	}
	defer func() { headerHost.title, headerHost.below, headerHost.inline = "", nil, nil }()
	view()
}

// newVoiceButton is Voices' primary button, 「+ 新建音色」: New voice's
// page (Clone, Design); its icon alone when the window is narrow.
func (a *app) newVoiceButton() func(narrow bool) {
	return func(narrow bool) {
		label := i18n.T("New voice")
		var b ui.Element
		if narrow {
			b = iconButton(icons.AddCircle, label)
		} else {
			b = primaryIconButton(icons.AddCircle, label).Label(label)
		}
		b.OnClick(func() {
			defer a.bump()
			a.navigate("/voices/new")
		})
	}
}

// newVoicePage is New voice (/voices/new): the two ways to make a
// voice as large cards — a title, two lines, what it needs, and a
// full-width button (Quick clone's the page's primary) — then the voices
// made last, with links to them.
func (a *app) newVoicePage() {
	c := ui.Current()
	t := c.Theme()
	pageHeader(i18n.T("New voice"), func() {
		ghostButton(i18n.T("My voices") + " ›").Label(i18n.T("My voices") + " ›").OnClick(func() {
			defer a.bump()
			a.navigate("/voices/mine")
		})
	})
	scrollView(a, "voices-new").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp5))).Children(func() {
			ui.Row().Key("nv-cards").Style(s.Gap(px(t, sp4)), s.Wrap(true), s.Align(s.Stretch)).Children(func() {
				flowCard("nv-clone", cloneIcon, i18n.T("Quick clone"),
					i18n.T("Clone a voice from a recording of someone speaking: a file, or record it here. Use it only with their consent."),
					i18n.T("10 seconds or more of clear speech, 30 seconds is best"), func() {
						primaryButton(i18n.T("Clone a voice")).Style(s.Width(s.Fill)).OnClick(func() {
							defer a.bump()
							a.startClone("")
						})
					})
				flowCard("nv-design", designIcon, i18n.T("Design a voice"),
					i18n.T("Describe a voice — gender, age, accent, style — or start from a preset. Listen to a few candidates and keep the one you like."),
					i18n.T("A description or a preset; no recording needed"), func() {
						uiButton(i18n.T("Start designing")).Key("nv-design-go").Style(s.Width(s.Fill)).OnClick(func() {
							defer a.bump()
							a.startDesign()
						})
					})
			})
			a.recentVoices()
			a.newVoiceTips()
		})
	})
}

// flowCard is a large card of New voice: ic, title, body, what the flow
// needs (a check mark and a line), and action (its full-width button) at
// its foot.
func flowCard(key string, ic icons.Icon, title, body, needs string, action func()) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	probeBox("card", ui.Column().Key(key)).Style(s.Padding(px(t, sp5)), s.Gap(px(t, sp3)), s.Radius(px(t, radiusCard)), s.Background(k.Subtle), s.Grow(1), s.Basis(px(t, 280)), s.MinWidth(px(t, 220))).Children(func() {
		ui.Box().Style(s.Width(px(t, 40)), s.Height(px(t, 40)), s.Radius(px(t, radiusControl)), s.Background(k.Bg), s.BorderWidth(1), s.BorderColor(k.Line), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Icon(ic.Linear).Style(s.Width(px(t, 20)), s.Height(px(t, 20)), s.TextColor(k.Text))
		})
		ui.Column().Style(s.Gap(px(t, 4)), s.Grow(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(px(t, fsSection)), s.FontWeight(600)).Role(ui.RoleHeading)
			ui.Text(body).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2))
		})
		ui.Row().Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.CheckCircle.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text3), s.NoShrink(true))
			ui.Text(needs).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.MinWidth(0))
		})
		ui.Row().Style(s.Padding(px(t, sp1), 0, 0)).Children(action)
	})
}

// madeHere are the voices made in this app (cloned or designed, not
// saved from Discover or imported), newest first, at most n.
func (a *app) madeHere(n int) []*core.Voice {
	var out []*core.Voice
	for i := range a.voices {
		v := &a.voices[i]
		if v.Origin == "" && (v.Kind == core.VoiceCloned || v.Kind == core.VoiceDesigned) {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(x, y *core.Voice) int { return y.CreatedAt.Compare(x.CreatedAt) })
	return out[:min(len(out), n)]
}

// recentVoices is 「最近做的音色」: a short list; a row opens the voice.
func (a *app) recentVoices() {
	c := ui.Current()
	t := curTheme(c)
	vs := a.madeHere(5)
	if len(vs) == 0 {
		return
	}
	ui.Column().Key("nv-recent").Style(s.Gap(px(t, sp1))).Children(func() {
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			sectionRow("nv-recent-title", i18n.T("Voices you made lately"), "")
			ui.Spacer()
			ghostButton(i18n.T("All my voices") + " ›").OnClick(func() {
				defer a.bump()
				a.voiceKind = kindAll
				a.navigate("/voices/mine")
			})
		})
		for _, v := range vs {
			playing := a.savedPlaying(v)
			id := v.ID
			hover := ui.NewSignal(false)
			voiceListRow(listRowSpec{key: "recent-" + v.ID, label: v.Name, state: rowState{playing: playing}, hover: hover, onClick: func() {
				a.openVoiceEditor(id)
				a.bump()
			}}, func() {
				voiceNameCell(v.ID, v.Name, mineKind(v)+" · "+i18n.Date(v.CreatedAt), a.portrait(v), playing, hover, nil)
			}, func() {
				previewToggle("play", playing).OnClick(func() {
					defer a.bump()
					a.previewSaved(v)
				})
				ghostButton(i18n.T("Open") + " ›").Style(s.FontSize(px(t, fsCaption))).OnClick(func() {
					defer a.bump()
					a.openVoiceEditor(id)
				})
			})
		}
	})
}

// newVoiceTips: the gallery, for those who need no voice of their own.
func (a *app) newVoiceTips() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Key("nv-discover").Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Padding(px(t, sp3)), s.Radius(px(t, radiusCard)), s.BorderWidth(1), s.BorderColor(k.Line)).Children(func() {
		ui.Icon(icons.Widget.Linear).Style(s.Width(px(t, 18)), s.Height(px(t, 18)), s.TextColor(k.Text2), s.NoShrink(true))
		ui.Text(i18n.T("Or start from one of the ready voices in Discover.")).Style(s.Grow(1), s.MinWidth(0))
		ghostButton(i18n.T("Discover") + " ›").Style(s.NoShrink(true)).OnClick(func() {
			defer a.bump()
			a.navigate("/voices/discover")
		})
	})
}
