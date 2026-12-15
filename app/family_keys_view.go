package main

// The views of shared keys (family_keys.go; family spec v1.0.4 §8.3):
// the offer of another app's key, the share checkbox, "Also updates it
// in …", "… has a different … key", the security note, the alert of
// removing a key other apps use, and the online translators' key row.
// Every family text shows only with another ActNow app's release build
// installed (familyUI), and names it.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/family"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// ensureKey reads a key's state once, when a view first shows it.
func (a *app) ensureKey(ks keySlot) *keyView {
	v := a.keyView(ks.id)
	if a.lib.keys != nil && !v.known && !v.busy {
		v.busy = true
		a.loadKey(ks, func(info family.KeyInfo) {
			a.keyView(ks.id).busy = false
			a.keyLoaded(ks)(info)
		})
	}
	return v
}

// vendorName is the vendor's name in the UI's language.
func vendorName(vendor string) string {
	return family.VendorName(vendor, strings.HasPrefix(i18n.Locale(), "zh"))
}

// keyOffer shows, instead of the key's input, another app's key for the
// vendor — "Use the DeepSeek key from Auralink (sk-…a1b2)" with [Use
// this key] and [Enter another key] — while AudioSmith has no key of
// its own; it reports whether it did. Nothing secret is read until the
// user clicks Use this key. primary: Use this key is the view's primary
// button (not on the Dub page, which has its own).
func (a *app) keyOffer(ks keySlot, primary bool) bool {
	c := ui.Current()
	v, ok := a.offering(ks)
	if !ok {
		return false
	}
	in := v.info
	t := curTheme(c)
	ui.Row().Key("key-offer").Style(s.Wrap(true), s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		ui.Text(i18n.T("Use the %s key from %s (%s)", vendorName(in.Vendor), in.From, in.Offer.Hint)).Style(s.Grow(1), s.MinWidth(px(t, 160)))
		use := func(label string) ui.Element { return ui.Button(label) }
		if primary {
			use = primaryButton
		}
		use(i18n.T("Use this key")).Key("key-use").Disabled(v.busy).OnClick(func() {
			defer a.bump()
			a.useFamilyKey(ks)
		})
		ui.Button(i18n.T("Enter another key")).Key("key-another").OnClick(func() {
			defer a.bump()
			v.another = true
		})
	})
	return true
}

// offering reports whether the key's input gives way to another app's
// key (keyOffer).
func (a *app) offering(ks keySlot) (*keyView, bool) {
	if a.lib.keys == nil || len(a.familyUI()) == 0 {
		return nil, false
	}
	v := a.ensureKey(ks)
	in := v.info
	return v, v.known && !v.another && in.Vendor != "" && in.Offer != nil && in.From != "" && !in.Own && !in.Shared && !in.ReadOnly
}

// keyNotes go under a key's input: the share checkbox (for a key not
// shared yet), "Shared across ActNow: …" while a new key for a
// shared one is typed, and "Auralink has a different DeepSeek key."
// with Use this key.
func (a *app) keyNotes(ks keySlot, typed string) {
	if a.lib.keys == nil {
		return
	}
	others := a.familyUI()
	if len(others) == 0 {
		return
	}
	if _, offered := a.offering(ks); offered {
		return // the offer stands for the input and its notes
	}
	v := a.ensureKey(ks)
	in := v.info
	if !v.known || in.Vendor == "" || in.ReadOnly {
		return
	}
	shows := !in.Shared || in.Shared && len(in.Others) > 0 && strings.TrimSpace(typed) != "" || in.Different && in.From != ""
	if !shows {
		return
	}
	if settingDepth > 0 {
		// In a Settings group: a foot of the key's row, not text against it.
		settingFoot("key-notes", func() { a.keyNoteLines(ks, v, typed) })
		return
	}
	a.keyNoteLines(ks, v, typed)
}

// keyNoteLines are keyNotes' lines.
func (a *app) keyNoteLines(ks keySlot, v *keyView, typed string) {
	c := ui.Current()
	t := c.Theme()
	in := v.info
	if !in.Shared {
		shareSig := usePtr(a, &v.share)
		ui.Checkbox(shareSig, i18n.T("Let other ActNow apps on this Mac use this key")).Key("key-share").Disabled(v.busy).OnChange(func() {
			v.share = shareSig.Peek()
			if v.share && in.Own {
				a.shareFamilyKey(ks)
			}
		})
	}
	if in.Shared && len(in.Others) > 0 && strings.TrimSpace(typed) != "" {
		caption(i18n.T("Shared across ActNow: the other apps get the new key too."))
	}
	if in.Different && in.From != "" {
		ui.Row().Key("key-different").Style(s.Wrap(true), s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			caption(i18n.T("%s has a different %s key.", in.From, vendorName(in.Vendor)))
			ui.Button(i18n.T("Use this key")).Key("key-use-theirs").Disabled(v.busy).OnClick(func() {
				defer a.bump()
				a.useFamilyKey(ks)
			})
		})
	}
}

// keySecurityHelp is the family spec's note on where shared keys live
// (§8.2), with the keys' settings.
func (a *app) keySecurityHelp() {
	if a.lib.keys == nil || len(a.familyUI()) == 0 {
		return
	}
	settingNote("key-security", i18n.T("Shared keys are stored in your login keychain. Like each app's own keys, other programs you run can read them with the security tool.")) // the family's wording (actnowkit credentials.TextSecurityHelp)
}

// keyAlerts asks before removing a key other apps use (spec §8.3): Stop
// using it here (the default) or Delete for all apps.
func (a *app) keyAlerts() {
	modalAlertDialogDynamic(usePtr(a, &a.keyAsk), func() (string, string, []ui.AlertButton) {
		ks, names := a.keyAskSlot, listJoin(a.keyAskNames)
		return i18n.T("%s also uses this key.", names), i18n.T("Stop using it here keeps the key for %s.", names), []ui.AlertButton{
			{Label: i18n.T("Cancel")},
			{Label: i18n.T("Delete for all apps"), Destructive: true, OnClick: func() { a.removeFamilyKeyNow(ks, true) }},
			{Label: i18n.T("Stop using it here"), OnClick: func() { a.removeFamilyKeyNow(ks, false) }},
		}
	})
}

// mtKeyRow is an online translator's API key on the Dub page (the
// Translate step's options): the offer of another app's key, else the
// key's input with Save and, once saved, Remove the key.
func (a *app) mtKeyRow(svc string) {
	c := ui.Current()
	if a.lib.keys == nil {
		return // tests: the key row needs the Keychain
	}
	t := curTheme(c)
	ks := mtKeySlot(a.prefs, svc)
	v := a.ensureKey(ks)
	if a.keyOffer(ks, false) {
		return
	}
	input := a.mtKeyInput(svc)
	ui.Row().Key("mt-key").Style(s.Wrap(true), s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		ui.TextInput(usePtr(a, input)).Password(true).Placeholder(i18n.T("API key")).Key("mt-key-input").Label(i18n.T("API key")).Style(s.Width(px(t, 220)))
		ui.Button(i18n.T("Save")).Key("mt-key-save").Disabled(strings.TrimSpace(*input) == "" || v.busy).OnClick(func() {
			defer a.bump()
			key := *input
			*input = ""
			a.saveFamilyKey(ks, key)
		})
		if v.info.Own || v.info.Shared {
			caption(i18n.T("A key is saved in the Keychain.")).Style(s.TextColor(s.Palette.Success))
			ui.Button(i18n.T("Remove the key")).Key("mt-key-remove").Disabled(v.busy).OnClick(func() {
				defer a.bump()
				a.removeFamilyKey(ks)
			})
		}
	})
	a.keyNotes(ks, *input)
	a.keySecurityHelp()
}

// mtKeyInput is what is typed in a translator's key input (not saved).
func (a *app) mtKeyInput(svc string) *string {
	if a.mtKeys == nil {
		a.mtKeys = map[string]*string{}
	}
	p := a.mtKeys[svc]
	if p == nil {
		p = new(string)
		a.mtKeys[svc] = p
	}
	return p
}
