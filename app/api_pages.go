package main

// The M5 pages in the shell: the API reference viewer's page, its route,
// title and the palette's entry (one call each from shell*.go). Tools are
// Developers' tab (developers_view.go), Integrations a Settings section
// (settings_integrations.go) and Developers' first tab.

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// m5PageTitle translates the M5 pages' titles.
func m5PageTitle(path string) (string, bool) {
	switch path {
	case "/api-reference":
		return i18n.T("API reference"), true
	}
	return "", false
}

// m5Route builds the M5 pages.
func (a *app) m5Route(r *ui.Route) bool {
	switch {
	case r.Match("/api-reference"):
		r.Title(i18n.T("API reference"))
		a.apiReferencePage()
	default:
		return false
	}
	return true
}

// m5Commands adds the palette's entries.
func (a *app) m5Commands(nav string, add func(id, group, title, en, keys string, enabled bool, run func())) {
	add("go/api-reference", nav, i18n.T("API reference"), "API reference OpenAPI docs", "", a.apiPort != 0, func() { a.navigate("/api-reference") })
}

// apiReferencePage shows the bundled reference viewer (RapiDoc, served
// by the API itself) in a web view.
func (a *app) apiReferencePage() {
	c := ui.Current()
	t := c.Theme()
	pageHeaderBar(pageHead{title: i18n.T("API reference"), parent: pageTitle("/developers"), up: "/developers", tools: func(bool) {
		iconButton(icons.SquareArrowRightUp, i18n.T("Open in the browser")).Disabled(a.apiPort == 0).OnClick(func() {
			defer a.bump()
			go mygo.Shell.OpenExternal(a.apiBaseURL() + "/docs")
		})
		iconButton(icons.Settings, i18n.T("Local API settings")).OnClick(func() {
			defer a.bump()
			a.navigate("/developers/api")
		})
	}})
	if a.apiPort == 0 {
		emptyState(icons.Programming, i18n.T("The Local API is not running."), "", func() {
			ui.Button(i18n.T("Settings")).Key("ref-settings-empty").OnClick(func() {
				defer a.bump()
				a.navigate("/developers/api")
			})
		})
		return
	}
	if a.apiDocs == nil && a.win != nil && a.apiDocsErr == "" {
		theme := ""
		if t.Dark {
			theme = "?theme=dark"
		}
		v, err := a.win.NewWebView(mygo.WebViewOptions{URL: a.apiBaseURL() + "/docs" + theme})
		if err != nil {
			a.apiDocsErr = err.Error()
		}
		a.apiDocs = v
	}
	if a.apiDocs == nil {
		msg := i18n.T("The reference opens in a web view of the app window.")
		if a.apiDocsErr != "" {
			msg = i18n.T("The reference could not open here: %s", a.apiDocsErr)
		}
		emptyState(icons.Programming, msg, "", func() {
			ui.Text(a.apiBaseURL()+"/docs").Style(s.Font(monoFont), s.FontSize(px(t, fsCaption)), s.Padding(px(t, 6), px(t, sp3)), s.Radius(px(t, radiusControl)), s.Background(tok(t).Subtle)).Selectable()
		})
		return
	}
	ui.WebView(a.apiDocs).Style(s.Grow(1))
}
