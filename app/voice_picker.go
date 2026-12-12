package main

// The voice picker the creation pages share (thread #60): Studio's
// inspector, the Stories and Audiobook casts, the dub's cast and line
// options. A trigger showing the chosen voice opens a list of the voices
// in groups; a row with a preview has a ▶ that plays it (■ stops it).
// One preview plays at a time, in the app's player; closing the list
// stops it. From the keyboard, as a select: with the focus on the
// trigger the arrows open the list and move in it, Enter and Space pick,
// Escape closes, and P plays the highlighted row's preview; Tab also
// reaches each row and its ▶.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// voiceOption is one row of a voice picker.
type voiceOption struct {
	value   string // what picking it chooses (unique in the picker)
	label   string
	sub     string // a second line: "Recommended", the voice's kind
	group   string // its section's title; a group's rows follow one another
	voice   *core.Voice
	preview voicePreview
	// action rows are commands (Clone a clip…), after a divider: picking
	// one never changes the choice; on shows it checked.
	action, on bool
	warn       bool // a missing or unusable voice
}

// voicePickerOpts tune a voice picker.
type voicePickerOpts struct {
	label  string      // what it picks, for accessibility: "Voice of A"
	text   string      // the trigger's text when no row is chosen ("" = None)
	voice  *core.Voice // … and its portrait
	locked bool
	width  float32 // the list's least width in DIPs (0: 280)
	// row draws the trigger as a selector row (Text to speech's settings,
	// 0.5 F3): a portrait or the initial, the name over sub, and ›.
	row bool
	sub string
	// title, when set, heads the open list (why it opened: 换音色重新生成).
	title string
	// onPick runs when a row is chosen (including action rows).
	onPick func(string)
}

// voicePickerState is the pickers' view state, by picker key.
type voicePickerState struct {
	open      map[string]bool
	openSigs  map[string]*ui.Signal[bool]
	highlight map[string]int // the row the arrows are on; -1 until they move
	// previewKey is the picker whose ▶ started the preview playing, and
	// previewID its player id: the picker stops it as it closes.
	previewKey, previewID string
}

// voicePickerOpen opens or closes picker key (tests and snapshots open
// it this way too).
func (a *app) voicePickerOpen(key string, open bool) {
	vp := &a.voicePickers
	if vp.open == nil {
		vp.open, vp.highlight = map[string]bool{}, map[string]int{}
	}
	if vp.openSigs == nil {
		vp.openSigs = map[string]*ui.Signal[bool]{}
	}
	vp.open[key] = open
	vp.highlight[key] = -1
	if !open {
		a.stopPickerPreview(key)
	}
	if sig, ok := vp.openSigs[key]; ok {
		sig.Set(open)
	}
}

// voicePicker picks one of opts; cur is the chosen value. Picking a row
// calls o.onPick (an action row too). key must be unique in its scope.
func (a *app) voicePicker(key, cur string, opts []voiceOption, o voicePickerOpts) {
	vp := &a.voicePickers
	if vp.open == nil {
		a.voicePickerOpen(key, false)
	}
	chosen := -1
	for i, op := range opts {
		if op.value == cur && !op.action {
			chosen = i
		}
	}
	label, voice, warn := o.text, o.voice, false
	if chosen >= 0 {
		label, voice, warn = opts[chosen].label, opts[chosen].voice, opts[chosen].warn
	}
	if label == "" {
		label = i18n.T("None")
	}
	open := vp.open[key] && !o.locked
	openSig := ui.NewSignal(open)
	if vp.openSigs == nil {
		vp.openSigs = map[string]*ui.Signal[bool]{}
	}
	vp.openSigs[key] = openSig
	ui.OnCleanup(func() {
		if vp.openSigs[key] == openSig {
			delete(vp.openSigs, key)
		}
	})
	listRev := ui.NewSignal(0)
	bumpList := func() { listRev.Set(listRev.Peek() + 1) }
	b := a.voicePickerTrigger(key, label, voice, warn, open, o)
	pick := func(i int) {
		if i < 0 || i >= len(opts) {
			return
		}
		vp.open[key] = false
		vp.highlight[key] = -1
		openSig.Set(false)
		a.stopPickerPreview(key)
		if (opts[i].action || opts[i].value != cur) && o.onPick != nil {
			o.onPick(opts[i].value)
		}
		a.bump()
	}
	// The keyboard, while the trigger has the focus.
	if !o.locked {
		b.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 {
				return false
			}
			isOpen := openSig.Peek()
			curHL := vp.highlight[key]
			move := func(i int) {
				if len(opts) > 0 {
					vp.highlight[key] = max(0, min(i, len(opts)-1))
				}
			}
			switch ev.Key {
			case ui.KeyDown:
				if !isOpen {
					vp.open[key], vp.highlight[key] = true, max(chosen, 0)
					openSig.Set(true)
				} else {
					move(max(curHL, chosen) + 1)
				}
				bumpList()
				return true
			case ui.KeyUp:
				if !isOpen {
					vp.open[key], vp.highlight[key] = true, max(chosen, 0)
					openSig.Set(true)
				} else {
					move(min(curHL, max(chosen, 0)) - 1)
					if vp.highlight[key] < 0 && chosen < 0 {
						move(0)
					}
				}
				bumpList()
				return true
			case ui.KeyHome:
				if isOpen {
					move(0)
					bumpList()
					return true
				}
			case ui.KeyEnd:
				if isOpen {
					move(len(opts) - 1)
					bumpList()
					return true
				}
			case ui.KeyEnter, ui.KeySpace:
				if isOpen && curHL >= 0 && curHL < len(opts) {
					pick(curHL)
					return true
				}
			case ui.KeyP:
				if isOpen && curHL >= 0 && curHL < len(opts) {
					if p := opts[curHL].preview; p.ok() {
						a.toggleVoicePreview(key, p)
						bumpList()
					}
					return true
				}
			}
			return false
		})
		b.OnClick(func() {
			next := !openSig.Peek()
			vp.open[key] = next
			vp.highlight[key] = -1
			openSig.Set(next)
			if !next {
				a.stopPickerPreview(key)
			}
		})
	}
	firstOpen := true
	ui.Watch(openSig.Get, func(v, _ bool) {
		if firstOpen {
			firstOpen = false
			return
		}
		if !v && vp.open[key] {
			vp.open[key] = false
			vp.highlight[key] = -1
			a.stopPickerPreview(key)
		}
	})
	a.voicePickerList(key, b, openSig, listRev, opts, chosen, o, pick)
	if !open {
		vp.highlight[key] = -1
		a.stopPickerPreview(key)
	}
}

// voicePickerTrigger is a picker's trigger, showing label (and voice's
// portrait; warn in the warning colour): it looks as ui.Select's does, or
// as a selector row (o.row).
func (a *app) voicePickerTrigger(key, label string, voice *core.Voice, warn, open bool, o voicePickerOpts) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	attrs := []s.Attr{
		s.Padding(t.Space(1.5), t.Space(3.5)), s.Gap(t.Space(1.5)), s.Radius(t.Radius),
		s.Background(s.Palette.Surface), s.TextColor(s.Palette.Text),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center), s.MinWidth(t.Space(35)),
	}
	if o.row {
		attrs = append(attrs, s.Padding(px(t, 7), px(t, 10)), s.Gap(px(t, sp2)), s.Radius(px(t, radiusControl)))
	}
	if !o.locked {
		attrs = append(attrs,
			s.Hover(s.Background(s.Palette.SurfaceHover)),
			s.Pressed(s.Background(s.Palette.SurfacePressed)),
		)
	}
	b := ui.ButtonBase().Key(key).Style(attrs...).Label(o.label).Tooltip(label).
		Disabled(o.locked).Role(ui.RolePopUpButton).Expanded(open)
	b.Children(func() {
		if o.row {
			var img *ui.Bitmap
			if voice != nil {
				img = a.portrait(voice)
			}
			selectorRowFace(label, o.sub, img, warn)
			return
		}
		if voice != nil {
			ui.Avatar(voice.Name, a.portrait(voice)).Style(s.Width(px(t, 18)), s.Height(px(t, 18)))
		}
		txt := ui.Text(label).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1))
		if warn {
			txt.Style(s.TextColor(s.Palette.Warning))
		}
		ui.Box().Style(s.Width(t.Space(2.5)), s.Height(t.Space(2.5)), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			p.StrokePath(&path, 1.5, s.Palette.TextMuted)
		})
	})
	return b
}

// voicePickerList is a picker's open list under its trigger b: the rows
// in their groups, the actions after a divider; chosen is checked, hl
// highlighted, and a click calls pick. It returns the row whose ▶ was
// pressed (nil none).
func (a *app) voicePickerList(key string, b ui.Element, open *ui.Signal[bool], listRev *ui.Signal[int], opts []voiceOption, chosen int, o voicePickerOpts, pick func(int)) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	winSize := c.Size()
	// Below the button, or above it where below is cramped, chosen here
	// as fitPopover does (popover_fit.go): MyGo 1.0 otherwise puts the
	// panel on the side its whole list fits, which is above, at the
	// window's top, for a long list.
	side := ui.SideBottom
	if _, above := popoverRoom(t, b.Bounds(), winSize.Peek().Height, px(t, 160)); above {
		side = ui.SideTop
	}
	ui.PopoverBase(b, open, func(panel ui.Element) {
		h := winSize.Peek().Height
		panel.Style(
			s.Margin(px(t, 4), 0, 0, 0), s.Padding(px(t, 4)), s.Radius(px(t, radiusControl+2)),
			s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.18)}),
			s.MinWidth(func() float32 { return b.Bounds().W }),
			s.MaxHeight(func() float32 {
				sz := winSize.Get()
				rm, _ := popoverRoom(c.Theme(), b.Bounds(), sz.Height, px(t, 160))
				return rm
			}),
		)
		width := o.width
		if width == 0 {
			width = 280
		}
		if o.title != "" {
			ui.Text(o.title).Style(s.FontSize(px(t, fsCaption)), s.FontWeight(600), s.MaxWidth(px(t, width)), s.Padding(px(t, 6), px(t, sp2), px(t, 4)))
		}
		ui.ScrollView().Key(key+"-scroll").Style(s.MaxHeight(h*0.6), s.MinHeight(0), s.Shrink(1)).Children(func() {
			ui.Column().Key(key+"-list").Style(s.MinWidth(px(t, width)), s.Gap(px(t, 1))).Children(func() {
				ui.Dynamic(func() {
					_ = listRev.Get()
					if a.rev != nil {
						_ = a.rev.Get()
					}
					hl := a.voicePickers.highlight[key]
					group, divided := "", false
					for i := range opts {
						idx := i
						op := &opts[i]
						if op.action && !divided {
							divided = true
							ui.Divider()
						}
						if !op.action && op.group != group {
							group = op.group
							if group != "" {
								ui.Text(group).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.Text3), s.Padding(px(t, 6), px(t, sp2), px(t, 2)))
							}
						}
						row := a.voiceRow(key, op, i == chosen || op.action && op.on, i == hl, listRev)
						if i == hl {
							b.ActiveDescendant(row)
						}
						row.OnClick(func() {
							pick(idx)
						})
					}
				})
			})
		})
	}, ui.Placement{Side: side, Align: s.Start})
}

// voiceRow is a picker's row: the voice (a button that picks it), its ▶
// and a check when chosen. It returns the button.
func (a *app) voiceRow(key string, op *voiceOption, chosen, highlighted bool, listRev *ui.Signal[int]) ui.Element {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	var btn ui.Element
	rowAttrs := []s.Attr{s.Radius(px(t, radiusControl)), s.Gap(px(t, 4)), s.Align(s.Center), s.PaddingEnd(px(t, 6))}
	switch {
	case highlighted:
		rowAttrs = append(rowAttrs, s.Background(k.Hover))
	case chosen:
		rowAttrs = append(rowAttrs, s.Background(k.Pressed), s.Hover(s.Background(k.Hover)))
	default:
		rowAttrs = append(rowAttrs, s.Hover(s.Background(k.Hover)))
	}
	row := ui.Row().Key(key + "-row-" + op.value).Style(rowAttrs...)
	row.Children(func() {
		btn = ui.ButtonBase().Key("pick").Style(s.Padding(px(t, 4), px(t, sp2)), s.Gap(px(t, 6)), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.MinHeight(px(t, 30))).Label(op.label).Checked(chosen)
		btn.Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				l := ui.Text(op.label).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				if op.warn {
					l.Style(s.TextColor(s.Palette.Warning))
				}
				if op.sub != "" {
					ui.Text(op.sub).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
				}
			})
		})
		if op.preview.ok() {
			playing := a.pl.Playing(op.preview.id)
			ic := icons.Play
			if playing {
				ic = icons.Pause
			}
			pb := iconButton(ic, previewTip(op.label, playing)).Style(s.Width(px(t, 24)), s.Height(px(t, 24)), s.NoShrink(true))
			if playing {
				pb.Style(s.Background(k.AccentSoft))
			}
			pv := op.preview
			pb.OnClick(func() {
				a.toggleVoicePreview(key, pv)
				listRev.Set(listRev.Peek() + 1)
			})
		}
		if chosen {
			iconMark(icons.CheckCircle, k.AccentInk, i18n.T("Chosen"))
		}
	})
	return btn
}

// toggleVoicePreview plays p (from picker key), or stops it if it plays.
func (a *app) toggleVoicePreview(key string, p voicePreview) {
	vp := &a.voicePickers
	if a.pl.Playing(p.id) {
		a.pl.Stop()
		vp.previewKey, vp.previewID = "", ""
		return
	}
	if a.dubPlayer.p != nil {
		a.dubStopPlayer()
	}
	limit := previewLimit
	if p.data != nil {
		limit = 0
	}
	if err := a.pl.PlayPreview(p.id, p.data, p.path, limit); err != nil {
		a.toastWarn(i18n.T("Cannot play: %v", err))
		return
	}
	vp.previewKey, vp.previewID = key, p.id
}

// stopPickerPreview stops the preview picker key started, if it plays.
func (a *app) stopPickerPreview(key string) {
	vp := &a.voicePickers
	if vp.previewKey != key {
		return
	}
	if a.pl.Current() == vp.previewID {
		a.pl.Stop()
	}
	vp.previewKey, vp.previewID = "", ""
}
