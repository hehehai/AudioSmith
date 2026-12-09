package main

// Settings → Integrations (0.5 F6): the apps and agents AudioSmith works
// with and the Local API they talk to are on the Developers page now
// (developers_view.go); this section points there, so the list is in one
// place. Its old paths (/settings/integrations/{slug}, /settings/api) go
// to Developers (shell_routes.go).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

func (a *app) integrationsSettings() {
	c := ui.Current()
	t := c.Theme()
	settingGroup("", func() {
		settingBlock("integ-moved", func() {
			ui.Row().Style(s.Gap(px(t, sp3)), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.CodeSquare.Linear).Style(s.Width(px(t, 20)), s.Height(px(t, 20)), s.TextColor(tok(t).Text2), s.NoShrink(true))
				ui.Column().Style(s.Gap(px(t, 2)), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(i18n.T("Integrations are on the Developers page")).Style(s.FontWeight(600))
					caption(i18n.T("Connect agents, MCP clients and scripts there: the setups, the Local API and its key.")).Style(s.Wrap(true))
				})
				primaryButton(i18n.T("Open Developers")).OnClick(func() {
					defer a.bump()
					a.navigate("/developers")
				})
			})
		})
		settingRow("integ-api", i18n.T("Local API"), i18n.T("Port, key, origins and sharing on the network."), func() {
			ui.Button(i18n.T("Open")).Key("integ-open-api").OnClick(func() {
				defer a.bump()
				a.navigate("/developers/api")
			})
		})
	})
}
