package main

// The ActNow family's sound picker (v2, 10-20): a pop-up button with the
// chosen sound that opens a compact panel: on top a search field (names,
// descriptions, tags), the type menu (All, Suggested, each group of the
// family's sounds, macOS's system sounds) and the volume button (a menu of
// VolumeSteps, the current one checked; its icon muted, low or high);
// under them one line per sound: ▶ (Hugeicons' play, like every audio
// playback button; pause in the accent while it plays, a click again
// stops it),
// the name and its type in a lighter tone, ✓ on the chosen one. Clicking
// a name chooses and plays it; the panel stays open while the user tries
// sounds. The panel is soundPanelW wide; the type and volume buttons share
// one face. The same picker in every family app, in its own tokens.

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/actnowkit/sounds"
)

// soundPickerSpec is what a sound picker shows and does.
type soundPickerSpec struct {
	Name    string  // the button's accessible name ("Pick Sound")
	Width   float32 // the button's width in DIPs (0: soundPickerW)
	Event   sounds.Event
	Choice  string // the event's choice now
	Off     bool   // sounds are off: the button dims (the panel still opens)
	Volume  int    // percent
	Catalog *sounds.Catalog
	System  []string                   // macOS's system sounds
	Label   func(choice string) string // a choice's name
	Choose  func(choice string)
	Preview func(choice string)
	// Stop stops the preview (nil: none); Playing is the choice a preview
	// plays and how long it has left ("" none; nil: ▶ shows no state).
	Stop    func()
	Playing func() (choice string, left time.Duration)
	// SetVolume sets the volume (nil: the panel has no volume button).
	SetVolume func(percent int)
}

// soundPickerState is a picker's panel: open, the type (pickSuggested,
// pickAll, pickSystem or a group's id) and the search text.
type soundPickerState struct {
	open  bool
	view  string
	query string
	rev   *ui.Signal[int]
}

var soundPickerStates = map[*ui.Context]map[string]*soundPickerState{}

func soundPickerStateFor(c *ui.Context, name string) *soundPickerState {
	m := soundPickerStates[c]
	if m == nil {
		m = map[string]*soundPickerState{}
		soundPickerStates[c] = m
	}
	st, ok := m[name]
	if !ok {
		st = &soundPickerState{rev: ui.NewSignal(0)}
		m[name] = st
	}
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
	}
	return st
}

const (
	pickSuggested = ""
	pickAll       = "*all"
	pickSystem    = "*macos"
)

// soundPicker is the button and its panel.
func soundPicker(sp soundPickerSpec) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	label := sp.Label(sp.Choice)
	w := sp.Width
	if w == 0 {
		w = soundPickerW
	}
	b := ui.ButtonBase().Key("btn").Style(style.Width(px(t, w)), style.Height(px(t, 26)), style.Padding(0, px(t, 8)), style.Gap(px(t, 6)), style.Align(style.Center), style.Radius(px(t, radiusControl)), style.Background(k.Hover), style.Hover(style.Background(k.Pressed)), style.NoShrink(true)).Label(sp.Name).Value(label).Tooltip(label)
	st := soundPickerStateFor(c, sp.Name)
	openSig := ui.NewSignal(st.open)
	ui.Watch(openSig.Get, func(v, _ bool) {
		st.open = v
	})
	b.OnClick(func() {
		st.open = !openSig.Peek()
		openSig.Set(st.open)
	})
	b.Children(func() {
		v := ui.Text(label).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Grow(1))
		mark := k.Text2
		if sp.Off {
			v.Style(style.TextColor(k.Text3))
			mark = k.Text3
		}
		ui.Icon(icons.AltArrowDown.Linear).Style(style.Width(px(t, 13)), style.Height(px(t, 13)), style.TextColor(mark))
	})
	ui.PopoverBase(b, openSig, func(panel ui.Element) {
		panel.Key("panel").Style(style.Width(px(t, soundPanelW)), style.Padding(px(t, 8)))
		popoverShell(t, panel).Label(i18n.T("Sounds")).Children(func() {
			ui.Column().Style(style.Gap(px(t, 6))).Children(func() {
				ui.Dynamic(func() {
					_ = st.rev.Get()
					soundPanel(sp, st)
				})
			})
		})
	})

}

// soundViewName names a type of the menu.
func soundViewName(sp soundPickerSpec, view, lang string) string {
	switch view {
	case pickAll:
		return i18n.T("All")
	case pickSuggested:
		return i18n.T("Suggested")
	case pickSystem:
		return i18n.T("macOS")
	}
	return sp.Catalog.GroupName(view, lang)
}

// soundPanel is the panel's content: the top line, then the list.
func soundPanel(sp soundPickerSpec, st *soundPickerState) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	lang := i18n.Locale()
	cat := sp.Catalog
	if cat == nil && st.view != pickSystem {
		st.view = pickSystem // a build without the family's sounds
	}
	ui.Row().Key("top").Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		// The field keeps its accessible name; its placeholder is short, so
		// that the top line fits soundPanelW.
		searchField("sound-q", localPtr(&st.query), i18n.T("Search sounds"), 0).Placeholder(i18n.T("Search")).AutoFocus().OnChange(func() {
			st.rev.Set(st.rev.Peek() + 1)
		}) // type to search at once
		soundTypeMenu(sp, st, lang)
		if sp.SetVolume != nil {
			soundVolumeMenu(sp)
		}
	})
	ui.ScrollView().Key("list").Style(style.MaxHeight(px(t, 300))).Children(func() {
		ui.Column().Style(style.Gap(px(t, 1))).Children(func() {
			rows := 0
			row := func(choice, name, kind string) {
				rows++
				soundRow(sp, st, choice, name, kind)
			}
			q := strings.TrimSpace(st.query)
			switch {
			case st.view == pickSystem:
				lq := strings.ToLower(q)
				for _, n := range sp.System {
					if lq == "" || strings.Contains(strings.ToLower(n), lq) {
						row(sounds.System(n), n, i18n.T("macOS"))
					}
				}
			default:
				var list []sounds.Sound
				switch {
				case st.view == pickSuggested && q == "":
					row(sounds.None, i18n.T("None"), "")
					list = cat.Suggested(sp.Event)
				case st.view == pickAll || st.view == pickSuggested:
					if q == "" {
						row(sounds.None, i18n.T("None"), "")
					}
					list = cat.Filter(sounds.Filter{Query: q})
				default:
					list = cat.Filter(sounds.Filter{Group: st.view, Query: q})
				}
				for _, s := range list {
					row(s.ID, s.Name.In(lang), cat.GroupName(s.Group, lang))
				}
			}
			if rows == 0 {
				ui.Text(i18n.T("No sounds match")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.Padding(px(t, 10), px(t, 8)))
			}
		})
	})
}

// soundMenuButton is the face of the panel's two menu buttons, the type
// and the volume: the trigger's look (its fill, corners, height and
// padding), darker under the pointer and while pressed.
func soundMenuButton(key, label, value string) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	b := ui.ButtonBase().Key(key).Style(style.Height(headerControlH(t)), style.Padding(0, px(t, 8)), style.Gap(px(t, 4)), style.Align(style.Center), style.Justify(style.Center), style.Radius(px(t, radiusControl)), style.Background(k.Hover), style.Hover(style.Background(k.Pressed)), style.Pressed(style.Background(k.Pressed)), style.NoShrink(true)).Label(label).Value(value).Tooltip(label + " " + value)
	return b
}

// soundTypeMenu is the type menu: All, Suggested, each group, macOS; as
// wide as its value.
func soundTypeMenu(sp soundPickerSpec, st *soundPickerState, lang string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	cur := soundViewName(sp, st.view, lang)
	b := soundMenuButton("type", i18n.T("Type"), cur).Style(style.MaxWidth(px(t, 112)))
	b.Children(func() {
		ui.Text(cur).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		ui.Icon(icons.AltArrowDown.Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text2))
	})
	b.Menu(func(m *ui.Menu) {
		var views []string
		if sp.Catalog != nil {
			views = append(views, pickAll, pickSuggested)
			for _, g := range sp.Catalog.Groups {
				views = append(views, g.ID)
			}
		}
		if len(sp.System) > 0 {
			views = append(views, pickSystem)
		}
		for i, v := range views {
			if i == 2 || v == pickSystem {
				m.Separator()
			}
			m.Item(soundViewName(sp, v, lang)).Checked(v == st.view).OnClick(func() {
				st.view = v
				st.rev.Set(st.rev.Peek() + 1)
			})
		}
	})
}

// soundVolumeMenu is the volume button, in the type menu's face: its icon
// says the level, its menu lists VolumeSteps loudest first, the current
// one checked.
func soundVolumeMenu(sp soundPickerSpec) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	cur := sounds.NearestVolumeStep(sp.Volume)
	ic := icons.VolumeLoud
	switch sounds.VolumeLevel(cur) {
	case 0:
		ic = icons.VolumeCross
	case 1:
		ic = icons.VolumeSmall
	}
	b := soundMenuButton("volume", i18n.T("Volume"), fmt.Sprintf("%d%%", cur))
	b.Children(func() {
		ui.Icon(ic.Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(k.Text2))
	})
	b.Menu(func(m *ui.Menu) {
		for i := len(sounds.VolumeSteps) - 1; i >= 0; i-- {
			v := sounds.VolumeSteps[i]
			label := fmt.Sprintf("%d%%", v)
			if v == 0 {
				label = i18n.T("Mute")
			}
			m.Item(label).Checked(v == cur).OnClick(func() {
				sp.SetVolume(v)
			})
		}
	})
}

// soundRow is one choice on one line: ▶ plays it (stops it while it
// plays); its name chooses and plays it; its type follows in a lighter
// tone; ✓ marks the chosen one.
func soundRow(sp soundPickerSpec, st *soundPickerState, choice, name, kind string) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	chosen := choice == sp.Choice
	playing := false
	if sp.Playing != nil {
		if ch, left := sp.Playing(); ch != "" {
			playing = ch == choice
			afterShown(left, func() {}) // redraw when it ends
		}
	}
	ui.Row().Key("row-"+choice).Style(style.Gap(px(t, 2)), style.Align(style.Center)).Children(func() {
		if choice != sounds.None {
			tip := i18n.T("Play %s", name)
			if playing {
				tip = i18n.T("Stop %s", name)
			}
			p := ghostBase().Style(style.Width(px(t, 26)), style.Height(px(t, 26)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Label(tip).Tooltip(tip).Selected(playing)
			col := k.Text2
			if playing {
				// Not Selected's accent (MyGo 1.0 paints it while checked).
				p.Style(style.Background(k.AccentSoft), style.Checked(style.Background(k.AccentSoft), style.TextColor(k.AccentInk)))
				col = k.AccentInk
			}
			p.Children(func() {
				ic := icons.Play
				if playing {
					ic = icons.Pause
				}
				ui.Icon(ic.Linear).Style(style.Width(px(t, 15)), style.Height(px(t, 15)), style.TextColor(col))
			})
			p.OnClick(func() {
				if playing && sp.Stop != nil {
					sp.Stop()
				} else {
					sp.Preview(choice)
				}
				st.rev.Set(st.rev.Peek() + 1)
			})
		} else {
			ui.Box().Style(style.Width(px(t, 26)), style.Height(px(t, 26)), style.NoShrink(true))
		}
		r := ui.ButtonBase().Key("pick").Style(style.Grow(1), style.MinWidth(0), style.Height(px(t, 26)), style.Padding(0, px(t, 8)), style.Gap(px(t, 6)), style.Align(style.Center), style.Radius(px(t, radiusControl))).Label(name).Selected(chosen)
		if chosen {
			// The pressed grey, not Selected's accent (MyGo 1.0 paints it
			// while checked; 0.10's Selected only said it).
			r.Style(style.Background(k.Pressed), style.Checked(style.Background(k.Pressed), style.TextColor(k.Text)))
		} else {
			r.Style(style.Hover(style.Background(k.Hover)))
		}
		r.OnClick(func() {
			sp.Choose(choice)
			if choice != sounds.None {
				sp.Preview(choice)
			}
			st.rev.Set(st.rev.Peek() + 1)
		})
		r.Children(func() {
			ui.Text(name).Style(style.TextColor(k.Text), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1))
			if kind != "" {
				ui.Text(kind).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.SingleLine(true), style.NoShrink(true))
			}
			ui.Box().Style(style.Grow(1))
			if chosen {
				ui.Icon(icons.Check.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.AccentInk))
			}
		})
	})
}

// soundPanelW is the panel's width in DIPs, the same in every family app,
// measured (10-20): the widest top line is the search field at its least
// (120, with its short placeholder), the type menu showing "Suggested"
// (97) and the volume button (32), with the gaps, the padding and the
// border: 279. The longest sound with its type ("Downlink Progress",
// "大功告成 进度") needs 194.
const soundPanelW = 280

// soundPickerW is the picker button's width.
const soundPickerW = 176

// dictSoundRows are a line per sound of dictation under Sounds: its
// picker (dictation_soundpicker.go) and Try.
func (a *app) dictSoundRows() {
	c := ui.Current()
	t := c.Theme()
	rows := []struct {
		ev          sounds.Event
		label, name string
		try         string
	}{
		{dictStartEvent, i18n.T("When listening starts"), i18n.T("Start sound"), i18n.T("Try the start sound")},
		{dictStopEvent, i18n.T("When listening stops"), i18n.T("Stop sound"), i18n.T("Try the stop sound")},
		{dictErrorEvent, i18n.T("When something goes wrong"), i18n.T("Error sound"), i18n.T("Try the error sound")},
	}
	prefs := a.dictSoundPrefs()
	ui.Column().Key("dict-sound-rows").Style(style.Padding(0, 0, 0, px(t, sp4))).Children(func() {
		for _, r := range rows {
			ev := r.ev
			settingRow("dict-sound-"+ev.ID, r.label, "", func() {
				choice := prefs.Choice(ev)
				soundPicker(soundPickerSpec{
					Name:      r.name,
					Event:     ev,
					Choice:    choice,
					Volume:    prefs.Volume,
					Catalog:   a.dictSoundCat,
					System:    a.systemSounds(),
					Label:     a.dictSoundLabel(ev),
					Choose:    func(ch string) { a.chooseDictSound(ev, ch) },
					Preview:   func(ch string) { a.dictPreview(ev, ch) },
					Stop:      a.dictPlayer.StopPreview,
					Playing:   a.dictPlayer.Previewing,
					SetVolume: a.setDictSoundVolume,
				})
				// Try: play while that sound plays (a click stops it).
				var ch string
				if a.dictPlayer != nil {
					var left time.Duration
					if ch, left = a.dictPlayer.Previewing(); ch != "" {
						a.refreshAfter(left) // redraw when it ends
					}
				}
				if ch != "" && ch == choice {
					iconButton(icons.Pause, r.try).OnClick(func() {
						defer a.bump()
						a.dictPlayer.StopPreview()
					})
				} else {
					iconButton(icons.Play, r.try).OnClick(func() {
						defer a.bump()
						a.dictPreview(ev, choice)
					})
				}
			})
		}
	})
}
