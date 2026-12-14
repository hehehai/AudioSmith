package main

// Dictation shortcut recording, validation and conflict reporting. The
// recorder's settings row remains with the other controls in dictation_settings.go.

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dictation"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// appShortcuts are the window's own shortcuts, which a global one would
// take from it.
func appShortcuts() map[string]string {
	m := map[string]string{
		"CmdOrCtrl+K": "Command palette", "CmdOrCtrl+E": "Engine quick switch", "CmdOrCtrl+,": "Settings",
		"CmdOrCtrl+Enter": "Generate", "CmdOrCtrl+Shift+L": "Show or hide the logs panel",
	}
	for i := range shortcutPages {
		m["CmdOrCtrl+"+itoa(i+1)] = "Go to a page"
	}
	return m
}

// conflictText explains a conflict.
func conflictText(c dictation.Conflict) string {
	if c.Owner == "app" {
		return i18n.T("AudioSmith uses it (%s).", conflictWhat(c.What))
	}
	return i18n.T("macOS uses it (%s).", conflictWhat(c.What))
}

// conflictWhat translates what a conflicting shortcut does.
func conflictWhat(what string) string {
	switch what {
	case "Spotlight":
		return i18n.T("Spotlight")
	case "Finder search":
		return i18n.T("Finder search")
	case "Select the previous input source":
		return i18n.T("Select the previous input source")
	case "Select the next input source":
		return i18n.T("Select the next input source")
	case "Emoji & Symbols":
		return i18n.T("Emoji & Symbols")
	case "Switch apps":
		return i18n.T("Switch apps")
	case "Switch windows":
		return i18n.T("Switch windows")
	case "Quit":
		return i18n.T("Quit")
	case "Close the window":
		return i18n.T("Close the window")
	case "Hide the app":
		return i18n.T("Hide the app")
	case "Minimize":
		return i18n.T("Minimize")
	case "Copy":
		return i18n.T("Copy")
	case "Paste":
		return i18n.T("Paste")
	case "Cut":
		return i18n.T("Cut")
	case "Undo":
		return i18n.T("Undo")
	case "Select all":
		return i18n.T("Select all")
	case "Screenshot", "Screenshot of a part", "Screenshot and recording":
		return i18n.T("Screenshots")
	case "Lock the screen":
		return i18n.T("Lock the screen")
	case "Force quit", "Force quit the front app":
		return i18n.T("Force quit")
	case "Show or hide the Dock":
		return i18n.T("Show or hide the Dock")
	case "Mission Control", "Application windows":
		return i18n.T("Mission Control")
	case "Full screen":
		return i18n.T("Full screen")
	case "Help menu":
		return i18n.T("Help menu")
	case "Settings":
		return i18n.T("Settings")
	case "Log out":
		return i18n.T("Log out")
	case "Empty the Trash":
		return i18n.T("Empty the Trash")
	case "Command palette":
		return i18n.T("Command palette")
	case "Engine quick switch":
		return i18n.T("Engine quick switch")
	case "Generate":
		return i18n.T("Generate")
	case "Show or hide the logs panel":
		return i18n.T("Show or hide the logs panel")
	case "Go to a page":
		return i18n.T("Go to a page")
	}
	return what
}

// startShortcutRecording listens for a new shortcut; the current one is
// released meanwhile, or pressing it would dictate.
func (a *app) startShortcutRecording() {
	f := &a.dictSet
	f.recording, f.pending, f.recErr = true, "", ""
	if a.dictKeys != nil && a.dictShortcut != "" {
		a.dictKeys.Unregister(a.dictShortcut)
		a.dictShortcut = ""
	}
}

// stopShortcutRecording ends listening and registers the setting's shortcut again.
func (a *app) stopShortcutRecording() {
	a.dictSet.recording = false
	a.applyDictShortcut()
}

// shortcutKeyNames name the keys a shortcut may use, as accelerators do.
var shortcutKeyNames = func() map[ui.Key]string {
	m := map[ui.Key]string{
		ui.KeySpace: "Space", ui.KeyEnter: "Enter", ui.KeyTab: "Tab", ui.KeyBackspace: "Backspace", ui.KeyDelete: "Delete",
		ui.KeyHome: "Home", ui.KeyEnd: "End", ui.KeyPageUp: "PageUp", ui.KeyPageDown: "PageDown",
		ui.KeyLeft: "Left", ui.KeyRight: "Right", ui.KeyUp: "Up", ui.KeyDown: "Down",
		ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".", ui.KeySlash: "/", ui.KeySemicolon: ";",
		ui.KeyQuote: "'", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]", ui.KeyBackslash: "\\", ui.KeyBackquote: "`",
	}
	for i := range 26 {
		m[ui.KeyA+ui.Key(i)] = string(rune('A' + i))
	}
	for i := range 10 {
		m[ui.Key0+ui.Key(i)] = string(rune('0' + i))
	}
	for i := range 12 {
		m[ui.KeyF1+ui.Key(i)] = "F" + itoa(i+1)
	}
	return m
}()

// shortcutFromKey makes an accelerator from a key press.
func shortcutFromKey(key ui.Key, mods ui.Modifiers) (string, error) {
	name, ok := shortcutKeyNames[key]
	if !ok {
		return "", dictation.ErrBadKey
	}
	var parts []string
	if mods&ui.Super != 0 {
		parts = append(parts, "Cmd")
	}
	if mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	s, err := dictation.ParseShortcut(strings.Join(append(parts, name), "+"))
	if err != nil {
		return "", err
	}
	return s.String(), nil
}

// recordKey takes a key while the recorder listens.
func (a *app) recordKey(ev ui.KeyEvent) bool {
	f := &a.dictSet
	if !f.recording {
		return false
	}
	if ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.stopShortcutRecording()
		a.bump()
		return true
	}
	if ev.Key == ui.KeyUnknown && ev.Physical == ui.KeyUnknown {
		// A modifier on its own (MyGo sends those since 0.8, named by Code
		// alone): the user is still pressing the combination.
		return true
	}
	key := ev.Key
	if _, ok := shortcutKeyNames[key]; !ok && ev.Physical != ui.KeyUnknown {
		key = ev.Physical // a letter of another script: its key's place
	}
	acc, err := shortcutFromKey(key, ev.Mods)
	if err != nil {
		if _, known := shortcutKeyNames[key]; known || ev.Mods != 0 {
			f.recErr = shortcutErrorText(err)
			a.bump()
		}
		return true
	}
	f.pending, f.recErr = acc, ""
	a.bump()
	return true
}

// saveShortcut keeps the shortcut heard, unless something else uses it.
func (a *app) saveShortcut(acc string) {
	f := &a.dictSet
	s, err := dictation.ParseShortcut(acc)
	if err != nil {
		f.recErr = shortcutErrorText(err)
		return
	}
	if cs := dictation.Conflicts(s, appShortcuts()); len(cs) > 0 {
		f.recErr = conflictText(cs[0])
		return
	}
	f.recording, f.pending = false, ""
	a.updateSettings(func(st *settings.Settings) { st.Dictation.Shortcut, st.Dictation.Enabled = s.String(), true })
	a.noteUsedBy(a.shortcutUsedBy(s.String())) // family_coord.go: the user saw "Also used by…"
	a.applyDictShortcut()
	if a.dictRegErr == "" {
		a.toast(i18n.T("Dictation shortcut: %s", s.Glyphs()))
	}
}

// dictationGlyphs shows the registered shortcut, "" when none.
func dictationGlyphs(acc string) string {
	if acc == "" {
		return ""
	}
	return dictation.GlyphsOf(acc)
}
