package main

// Standard MyGo controls with AudioSmith's unified control corner radius.
//
// Pinned MyGo's built-in Button, PrimaryButton, TextInput, TextArea, Select,
// Combobox, Autocomplete, MenuButton, and Toggle hardcode style.Radius(6)
// instead of reading Theme.Radius. Every non-test view in app/ constructs
// these controls through the thin wrappers below so they consistently use
// px(t, radiusControl), while callers can still override the radius with a
// subsequent .Style(style.Radius(...)).

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func controlRadius() s.Attr {
	return s.Radius(px(curTheme(ui.Current()), radiusControl))
}

func controlHeight() s.Attr {
	t := curTheme(ui.Current())
	return s.Of(s.Height(controlH(t)), s.Padding(0, t.Space(3.5)))
}

func uiButton[V ui.StringValue](label V) ui.Element {
	return ui.Button(label).Style(controlRadius(), controlHeight())
}

func uiPrimaryButton[V ui.StringValue](label V) ui.Element {
	return ui.PrimaryButton(label).Style(controlRadius(), controlHeight())
}

func uiTextInput(value *ui.Signal[string]) *ui.TextInputElement {
	el := ui.TextInput(value)
	el.Style(controlRadius())
	return el
}

func uiTextArea(value *ui.Signal[string]) *ui.TextAreaElement {
	el := ui.TextArea(value)
	el.Style(controlRadius())
	return el
}

func uiSelect[V ui.ListValue[string]](selected *ui.Signal[string], options V) ui.Element {
	return ui.Select(selected, options).Style(controlRadius(), controlHeight())
}

func uiCombobox[V ui.ListValue[string]](selected *ui.Signal[string], options V) *ui.TextInputElement {
	el := ui.Combobox(selected, options)
	el.Style(controlRadius())
	return el
}

func uiAutocomplete[V ui.ListValue[string]](value *ui.Signal[string], suggestions V) *ui.TextInputElement {
	el := ui.Autocomplete(value, suggestions)
	el.Style(controlRadius())
	return el
}

func uiMenuButton(label string, build func(m *ui.Menu)) ui.Element {
	return ui.MenuButton(label, build).Style(controlRadius(), controlHeight())
}

func uiToggle(on *ui.Signal[bool], label string) ui.Element {
	return ui.Toggle(on, label).Style(controlRadius(), controlHeight())
}
