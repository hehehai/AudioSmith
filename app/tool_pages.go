package main

// The tool pages 0.5 F1 adds to the sidebar: Voice isolator's routes
// (/isolate, isolate_view.go since F2), and Dictation (/dictation): the
// shortcut, a box to try it in and the recent dictations. Developers'
// route is here too (developers_view.go builds the page).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// toolPagesState is the pages' view state.
type toolPagesState struct {
	dictTry      string // Dictation's box to try it in
	dictTryFocus bool   // the box takes the focus (Start in it)
	devTab       int    // Developers' tab: its path's (developers_view.go)
	devSeg       int    // Developers' 编程代理 | MCP | cURL
}

// toolPageTitle translates the pages' titles.
func toolPageTitle(path string) (string, bool) {
	switch path {
	case "/isolate":
		return i18n.T("Voice isolator"), true
	case "/dictation":
		return i18n.T("Dictation"), true
	case "/developers":
		return i18n.T("Developers"), true
	}
	return "", false
}

// toolRoute builds the pages.
func (a *app) toolRoute(r *ui.Route) bool {
	switch {
	case r.Match("/isolate"):
		r.Title(i18n.T("Voice isolator"))
		a.isolatePage() // isolate_view.go (F2)
	case r.Match("/isolate/{id}"):
		r.Title(i18n.T("Voice isolator") + " · " + a.isoTitleOf(r.Param("id")))
		a.isolationPage(r.Param("id"))
	case r.Match("/dictation"):
		r.Title(i18n.T("Dictation"))
		a.dictationPage()
	case r.Match("/developers"):
		r.Title(i18n.T("Developers"))
		a.devTab = 0
		a.developersPage("")
	case r.Match("/developers/api"):
		r.Title(i18n.T("Developers") + " · " + i18n.T("Local API"))
		a.devTab = 1
		a.developersPage("")
	case r.Match("/developers/tools"):
		r.Title(i18n.T("Developers") + " · " + i18n.T("Tools"))
		a.devTab = 2
		a.developersPage("")
	case r.Match("/developers/{slug}"):
		r.Title(i18n.T("Developers"))
		a.developersPage(r.Param("slug"))
	default:
		return false
	}
	return true
}

// dictationPage is Dictation: its shortcut (set in Settings → Dictation),
// a box to try it in, and the recent dictations (transcripts of the
// dictation source, as History keeps them).
func (a *app) dictationPage() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	pageHeader(i18n.T("Dictation"), func() {
		ghostButton(i18n.T("Settings")).Label(i18n.T("Dictation settings")).OnClick(func() {
			defer a.bump()
			a.navigate("/settings/dictation")
		})
	})
	scrollView(a, "tool-main").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp4))).Children(func() {
			caption(i18n.T("Dictate into any app: press the shortcut, speak, and the text is typed where your cursor is. Speech stays on this Mac.")).Style(s.Wrap(true))
			card().Children(func() {
				ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Keyboard.Linear).Style(s.Width(px(t, 20)), s.Height(px(t, 20)), s.TextColor(k.Text2), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
						ui.Text(i18n.T("Dictation shortcut")).Style(s.FontWeight(600))
						switch {
						case !a.prefs.Dictation.Enabled:
							caption(i18n.T("Off. Turn it on in Settings → Dictation."))
						case a.dictShortcut != "":
							caption(i18n.T("Press %s in any app.", dictationGlyphs(a.dictShortcut)))
						default:
							caption(orDash(a.dictRegErr))
						}
					})
					if a.dictShortcut != "" {
						kbd(dictationGlyphs(a.dictShortcut))
					}
				})
			})
			sectionTitle(i18n.T("Try it"))
			box := ui.TextArea(usePtr(a, &a.dictTry)).Lines(3, 6).Placeholder(i18n.T("Click here, then press the shortcut and speak…")).Key("dict-try").Label(i18n.T("Try it"))
			if a.dictTryFocus {
				a.dictTryFocus = false
				box.Focus()
			}
			ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
				live := a.dict != nil && a.dict.phase.live()
				label := i18n.T("Start dictation")
				if live {
					label = i18n.T("Stop dictation")
				}
				ui.Button(label).Key("dict-try-go").OnClick(func() {
					defer a.bump()
					a.dictTryFocus = true // the text goes where the focus is: the box
					a.dictToggle()
				})
				if a.dictTry != "" {
					ghostButton(i18n.T("Read it in Text to speech")).OnClick(func() {
						defer a.bump()
						a.homeToStudio(a.dictTry) // home_route.go
					})
				}
			})
			a.recentDictations()
		})
	})
}

// recentDictations lists the latest dictations kept (Settings → Privacy
// decides whether they are): a click opens the transcript.
func (a *app) recentDictations() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	var list []core.Transcript
	for _, tr := range a.trList {
		if tr.Source == core.SourceDictation {
			list = append(list, tr)
			if len(list) == 8 {
				break
			}
		}
	}
	sectionTitle(i18n.T("Recent dictations"))
	if len(list) == 0 {
		caption(i18n.T("Your dictations show here, if Settings → Privacy keeps them."))
		return
	}
	ui.Column().Key("dict-recent").Style(s.Gap(px(t, 2))).Children(func() {
		for _, tr := range list {
			text := trSubtitle(tr)
			row := ui.ButtonBase().Key("dict-"+tr.ID).Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Padding(px(t, sp2)), s.Radius(px(t, radiusControl))).Label(orDash(text))
			row.Style(s.Hover(s.Background(k.Hover)))
			row.Children(func() {
				ui.Icon(micIcon.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text2), s.NoShrink(true))
				ui.Text(orDash(text)).Style(s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(0))
				meta := ago(tr.CreatedAt)
				if tr.App != "" {
					meta = tr.App + " · " + meta
				}
				ui.Text(meta).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
			})
			row.OnClick(func() {
				defer a.bump()
				a.navigate("/transcripts")
				a.selectTranscript(tr.ID)
			})
		}
	})
}
