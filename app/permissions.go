package main

// Settings → Permissions: the macOS permissions AudioSmith uses, their
// state, and the way to grant them. Microphone (recording, dictation)
// and Accessibility (dictation typing into other apps). They are read
// again when AudioSmith comes to the front, and with Check again.

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dictation"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// System Settings panes.
const (
	privacyMicrophone    = "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
	privacyAccessibility = "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
)

// permissionsState is what the page last read.
type permissionsState struct {
	mic     dictation.Permission
	access  bool
	checked bool
}

// recheckPermissions reads the permissions (cheap system calls).
func (a *app) recheckPermissions() {
	if a.dictSys == nil {
		return
	}
	a.perms = permissionsState{mic: a.dictSys.Microphone(), access: a.dictSys.AccessibilityTrusted(), checked: true}
}

// openPrivacy opens a pane of System Settings.
func (a *app) openPrivacy(url string) {
	c := ui.Current()
	if a.win == nil {
		c.OpenURL(url)
		return
	}
	go mygo.Shell.OpenExternal(url)
}

func permissionText(p dictation.Permission) (string, bool) {
	switch p {
	case dictation.PermissionGranted:
		return i18n.T("Allowed"), true
	case dictation.PermissionDenied:
		return i18n.T("Not allowed"), false
	case dictation.PermissionRestricted:
		return i18n.T("Restricted by your organisation"), false
	case dictation.PermissionNotDetermined:
		return i18n.T("Not asked yet"), false
	}
	return i18n.T("Unknown"), false
}

func (a *app) permissionsSettings() {
	a.revealAnchor("permissions")

	if !a.perms.checked {
		a.recheckPermissions()
	}
	subHeading(i18n.T("Permissions"))
	caption(i18n.T("Used only for what each row says; audio never leaves this Mac."))
	settingGroup("", func() {
		badge := func(text string, ok bool) {
			if ok {
				statusMark(icons.CheckCircle, s.Palette.Success, text)
			} else {
				statusMark(icons.DangerTriangle, s.Palette.Warning, text)
			}
		}
		micText, micOK := permissionText(a.perms.mic)
		settingRow("perm-mic", i18n.T("Microphone"), i18n.T("Recording voices, transcribing recordings, and dictation."), func() {
			badge(micText, micOK)
			if a.perms.mic == dictation.PermissionNotDetermined {
				ghostButton(i18n.T("Ask")).OnClick(func() {
					defer a.bump()
					sys := a.dictSys
					a.async(func() {
						sys.RequestMicrophone(func(bool) { a.post(a.recheckPermissions) })
					})
				})
			}
			if !micOK {
				ghostIconButton(icons.SquareArrowRightUp, i18n.T("Open System Settings")).Label(i18n.T("Open System Settings")).OnClick(func() {
					defer a.bump()
					a.openPrivacy(privacyMicrophone)
				})
			}
		})
		accText, accOK := i18n.T("Not allowed"), a.perms.access
		if accOK {
			accText = i18n.T("Allowed")
		}
		settingRow("perm-access", i18n.T("Accessibility"), i18n.T("Lets dictation type the text into other apps (⌘V). Without it the text is copied and you paste it."), func() {
			badge(accText, accOK)
			if !accOK {
				ghostButton(i18n.T("Ask")).Tooltip(i18n.T("Adds AudioSmith to the list in System Settings")).OnClick(func() {
					defer a.bump()
					a.dictSys.PromptAccessibility()
					a.recheckPermissions()
				})
				ghostIconButton(icons.SquareArrowRightUp, i18n.T("Open System Settings")).Label(i18n.T("Open System Settings")).OnClick(func() {
					defer a.bump()
					a.openPrivacy(privacyAccessibility)
				})
			}
		})
		settingRow("perm-recheck-row", i18n.T("Changed in System Settings"), i18n.T("After you change a permission, macOS may ask to quit and reopen AudioSmith. Global shortcuts need no permission."), func() {
			secondaryIconButton(icons.Refresh, i18n.T("Check again")).Label(i18n.T("Check again")).OnClick(func() {
				defer a.bump()
				a.recheckPermissions()
			})
		})
	})
}
