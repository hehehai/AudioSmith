package main

// The recorder pill: a borderless, transparent, always-on-top window at
// the bottom of the display under the pointer, shown without taking the
// keyboard (orderFrontRegardless), so the app being dictated into keeps
// its focus. It says what dictation does, with the input level and the
// time while listening, Stop, and × (cancel, or close); Escape cancels
// (a global shortcut while it shows). It hides by itself after a
// dictation is typed (0.7 s) or copied (4 s).

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// Size of the pill, in DIPs; it sits pillLift above the bottom of the
// display's work area.
const (
	pillWidth  = 400
	pillHeight = 68
	pillLift   = 96
	// pillPad is the clear margin round the pill inside its window, for
	// the pill's own shadow: the window has none (macOS would draw its
	// rectangle's shadow and outline, with corners unlike the pill's).
	pillPad = 16
	// The window: the pill and its margin.
	pillWinWidth  = pillWidth + 2*pillPad
	pillWinHeight = pillHeight + 2*pillPad
)

// pillWindow is the pill's window, made at its first use.
type pillWindow struct {
	win      *mygo.Window
	visible  bool // requested by dictation
	occluded bool // this window's WindowHidden, independent of the main window
	rev      *ui.Signal[int]
}

func (p *pillWindow) sig() *ui.Signal[int] {
	if p.rev == nil {
		p.rev = ui.NewSignal(0)
	}
	return p.rev
}

func (p *pillWindow) touch() {
	if p.rev != nil {
		p.rev.Set(p.rev.Peek() + 1)
	}
}

// showPill places the pill on the display under the pointer and shows it.
func (a *app) showPill() {
	a.dictPill.visible = true
	a.dictRefresh() // refresh an existing pill even if Hide sent no occlusion event
	if a.win == nil {
		return // tests: the state is enough
	}
	if a.dictPill.win == nil {
		a.dictPill.win = mygo.NewWindow(mygo.WindowOptions{
			Title: "AudioSmith Dictation", Width: pillWinWidth, Height: pillWinHeight, UseContentSize: true,
			Frameless: true, Transparent: true, DisableShadow: true, AlwaysOnTop: true, Hidden: true, SkipTaskbar: true,
			DisableResize: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
			Content: ui.View(a.pillView),
		})
		a.dictPill.win.SetVisibleOnAllWorkspaces(true)
	}
	w := a.dictPill.win
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	w.SetPosition(wa.X+(wa.Width-pillWinWidth)/2, wa.Y+wa.Height-pillHeight-pillLift-pillPad)
	w.ShowInactive()
}

// hidePill hides it.
func (a *app) hidePill() {
	a.dictPill.visible = false
	if w := a.dictPill.win; w != nil {
		w.Hide()
	}
}

// pillView is the pill's content.
func (a *app) pillView() {
	c := ui.Current()
	th := *ui.DarkTheme()
	styleTheme(&th) // the design's dark tokens (ui_tokens.go)
	c.Root().Style(style.Background(style.Transparent))
	if a.win == nil {
		c.DisableAnimations()
	}
	sig := a.dictPill.sig()
	// Job updates run even between frames. Keep the session current but
	// rebuild the pill just once when its own surface shows again.
	ui.Watch(c.WindowHidden().Get, func(hidden, wasHidden bool) {
		a.dictPill.occluded = hidden
		if wasHidden && !hidden {
			a.dictRefresh()
		}
	})
	afterShownEffect(100*time.Millisecond, func() bool {
		_ = sig.Get()
		return a.dict != nil && a.dict.phase.live()
	}, a.dictRefresh)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(pillPad)).Children(func() {
		ui.Dynamic(func() {
			_ = sig.Get()
			s := a.dict
			if s == nil {
				return
			}
			ui.ThemeScope(&th, func() { a.pill(s) })
		})
	})
}

// pill is the pill itself, inside its window's margin.
func (a *app) pill(s *dictSession) {
	ui.Row().Key("pill").Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(pillHeight/2), style.Background(style.RGBA(22, 22, 26, 0.94)), style.BorderWidth(1), style.BorderColor(style.RGBA(255, 255, 255, 0.12)), style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 16, Spread: 0, Color: style.RGBA(0, 0, 0, 0.32)}), style.Padding(0, 14, 0, 18), style.Gap(12), style.Align(style.Center)).DragWindow().Children(func() {
		a.pillIndicator(s)
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
			ui.Text(s.status()).Style(style.FontSize(14), style.FontWeight(style.Bold), style.TextColor(style.RGB(245, 245, 247)), style.SingleLine(true), style.Ellipsis("…"))
			sub, color := a.pillDetail(s), style.RGBA(235, 235, 245, 0.6)
			if s.phase == dictError {
				color = style.Palette.Danger
			}
			if s.phase == dictListening {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Text(clock(time.Since(s.started).Seconds())).Style(style.FontSize(12), style.Font("monospace"), style.TextColor(color))
					ui.Meter(float64(levelFraction(s.level)), 0, 1, nil).Style(style.Width(120)).Label(i18n.T("Input level"))
				})
			} else if sub != "" {
				ui.Text(sub).Style(style.FontSize(11), style.TextColor(color), style.MaxLines(2), style.Ellipsis("…"))
			}
		})
		if s.phase == dictListening || s.phase == dictStarting {
			recordButton(i18n.T("Stop")).OnClick(func() {
				defer a.bump()
				a.dictStop()
			})
		}
		if s.need != nil && s.phase == dictError {
			ui.Button(i18n.T("Open Models")).Key("pill-models").OnClick(func() {
				defer a.bump()
				a.dictHide()
				a.showMainWindow()
				a.navigate("/models")
			})
		}
		closeLabel := i18n.T("Close")
		if s.phase.live() {
			closeLabel = i18n.T("Cancel (Esc)")
		}
		ui.ButtonBase().Key("pill-close").Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(14)).Label(closeLabel).Children(func() {
			ui.Icon(icons.Close.Linear()).Style(style.Width(16), style.Height(16), style.TextColor(style.RGBA(235, 235, 245, 0.7)))
		}).OnClick(func() {
			defer a.bump()
			if s.phase.live() {
				a.dictCancel()
			} else {
				a.dictHide()
			}
		})
	})
}

var copyIcon = icons.Copy

// pillIndicator: a red dot while listening, a spinner while working, a
// mark at the end.
func (a *app) pillIndicator(s *dictSession) {
	c := ui.Current()
	t := curTheme(c)
	switch s.phase {
	case dictListening:
		ui.Box().Style(style.Width(12), style.Height(12), style.Radius(6), style.Background(tok(t).Record))
	case dictStarting, dictTranscribing, dictCleaning, dictInserting:
		ui.Spinner()
	case dictInserted:
		ui.Icon(icons.CheckCircle.Bold()).Style(style.Width(18), style.Height(18), style.TextColor(style.Palette.Success))
	case dictCopied:
		ui.Icon(copyIcon.Linear()).Style(style.TextColor(style.RGB(245, 245, 247)))
	case dictError:
		ui.Icon(icons.DangerCircle.Bold()).Style(style.Width(18), style.Height(18), style.TextColor(style.Palette.Danger))
	default:
		ui.Icon(micIcon.Linear()).Style(style.TextColor(style.RGB(245, 245, 247)))
	}
}

// pillDetail is the pill's second line.
func (a *app) pillDetail(s *dictSession) string {
	switch s.phase {
	case dictStarting:
		if s.target.Name != "" {
			return i18n.T("For %s", s.target.Name)
		}
	case dictTranscribing, dictCleaning, dictInserting:
		if s.target.Name != "" {
			return i18n.T("For %s", s.target.Name)
		}
	case dictInserted:
		return s.text
	case dictCopied:
		if s.note != "" {
			return s.note
		}
		return s.text
	case dictError, dictNoSpeech:
		return s.note
	}
	return ""
}

// showMainWindow brings the main window back (it may be hidden in the
// menu bar).
func (a *app) showMainWindow() {
	if a.win != nil {
		a.win.Show()
	}
}
