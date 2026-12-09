package main

// Settings → Feedback: this Mac's feedback (the window's HistoryPanel,
// with the button opening the feedback window), the web form and the
// GitHub issue (feedback_window.go makes the window).

import (
	"github.com/egoist/mygo/ui"

	"github.com/hehehai/AudioSmith/internal/i18n"
)

// feedbackSection builds Settings → Feedback.
func (a *app) feedbackSection() {
	if a.fbWin != nil {
		settingGroup(i18n.T("Your feedback"), func() {
			settingBlock("fb-panel", func() { a.fbWin.HistoryPanel() })
		})
	}
	settingGroup(i18n.T("Other ways"), func() { a.fbOtherWays() })
}

// fbOtherWays: the site's form, and an issue on GitHub (public).
func (a *app) fbOtherWays() {
	settingRow("fb-web", i18n.T("Send feedback on the web"), "actnow.dev", func() {
		ui.Button(i18n.T("Open")).Key("fb-web-open").OnClick(func() {
			defer a.bump()
			openExternal(a.fbWebURL())
		})
	})
	settingRow("fb-github", i18n.T("Or open an issue on GitHub"), i18n.T("Public: anyone can read it. Settings → Advanced → Report a bug fills in the diagnostics."), func() {
		ui.Button(i18n.T("Open GitHub")).Key("fb-github-open").OnClick(func() {
			defer a.bump()
			openExternal(issuesURL)
		})
	})
}
