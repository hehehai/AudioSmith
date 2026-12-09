package main

// Settings → Appearance: the sidebar's layout (M7a). (0.3 replaced M7a's
// accent palettes with one accent: ui_tokens.go.)

import (
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// sidebarRow chooses the sidebar's layout.
func (a *app) sidebarRow() {
	rail := 0
	if a.prefs.Appearance.Rail {
		rail = 1
	}
	settingRow("sidebar-style", i18n.T("Sidebar"), i18n.T("Icons only leaves the pages more room; names show on pointing."), func() {
		ui.Segmented(usePtr(a, &rail), i18n.T("Names and icons"), i18n.T("Icons only")).Key("sidebar-seg").Label(i18n.T("Sidebar")).OnChange(func() {
			a.pullPtr(&rail)
			defer a.bump()
			a.setRail(rail == 1)
		})
	})
}
