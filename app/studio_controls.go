package main

// The composer's controls: the "+ Insert" menu of markup (Alt+/) and the
// language picker. What they offer follows the model: its catalogue
// capabilities and its render traits (services.TraitsFor). The voice and
// generation settings are in the inspector (studio_inspector.go).

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/text/markup"
)

// composerState is the composer's view state.
type composerState struct {
	insertOpen bool
	langOpen   bool
	langQuery  string
	// undoToast, when set, is shown as a toast with Undo (an import).
	undoToast string
	// panel: the inspector shown or hidden by its toggle; panelAuto
	// while the toggle was not used (shown when the window is wide
	// enough).
	panel, panelSet bool
}

// insertItem is an entry of the insert menu.
type insertItem struct {
	key, label  string
	open, close string // text before and after the selection
	hint        string // what it inserts, as shown; open when empty
	nonVerbal   bool
}

func pauseItems() []insertItem {
	return []insertItem{
		{key: "pause", label: i18n.T("Short pause"), open: "[pause]"},
		{key: "pause-500", label: i18n.T("Half a second"), open: "[pause 500ms]"},
		{key: "pause-1s", label: i18n.T("One second"), open: "[pause 1s]"},
		{key: "pause-2s", label: i18n.T("Two seconds"), open: "[pause 2s]"},
	}
}

func deliveryItems() []insertItem {
	return []insertItem{
		{key: "slow", label: i18n.T("Slower"), open: "[slow]", close: "[/slow]"},
		{key: "fast", label: i18n.T("Faster"), open: "[fast]", close: "[/fast]"},
		{key: "spell", label: i18n.T("Spell out"), open: "[spell]", close: "[/spell]"},
	}
}

// nonVerbalLabel names a non-verbal tag.
func nonVerbalLabel(tag string) string {
	switch tag {
	case "laughter":
		return i18n.T("Laughter")
	case "chuckle":
		return i18n.T("Chuckle")
	case "sigh":
		return i18n.T("Sigh")
	case "breath":
		return i18n.T("Breath")
	case "cough":
		return i18n.T("Cough")
	case "throat_clearing":
		return i18n.T("Throat clearing")
	case "confirmation-en":
		return i18n.T("Agreement (“mm-hm”)")
	case "dissatisfaction-hnn":
		return i18n.T("Displeasure (“hnn”)")
	}
	if rest, ok := strings.CutPrefix(tag, "question-"); ok {
		return i18n.T("Question (“%s?”)", rest)
	}
	if rest, ok := strings.CutPrefix(tag, "surprise-"); ok {
		return i18n.T("Surprise (“%s!”)", rest)
	}
	return tag
}

// insertMenu is the Insert button and its menu of markup.
func (a *app) insertMenu(narrow bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	tr := a.traits()
	var btn ui.Element
	if narrow {
		btn = iconButton(icons.AddCircle, i18n.T("Insert"))
	} else {
		btn = dropButton(icons.AddCircle, i18n.T("Insert"))
	}
	btn.Tooltip(i18n.T("Insert a pause, a delivery change or an expression (⌥/)"))
	btn.OnClick(func() {
		defer a.bump()
		a.composer.insertOpen = !a.composer.insertOpen
	})
	ui.Popover(btn, usePtr(a, &a.composer.insertOpen), func(panel ui.Element) {
		panel.Style(popoverMotion())
		ui.Column().Key("insert-menu").Style(style.Width(px(t, 260)), style.Gap(px(t, 2)), style.Padding(px(t, 4))).Children(func() {
			section := func(title string) {
				ui.Text(title).Style(style.FontSize(px(t, fsMicro)), style.FontWeight(600), style.TextColor(k.Text3), style.Padding(px(t, sp2), px(t, sp2), px(t, 2)))
			}
			item := func(it insertItem, disabled bool) {
				row := ui.ButtonBase().Key("ins-"+it.key).Style(style.Padding(px(t, 5), px(t, sp2)), style.Radius(px(t, radiusControl))).Label(it.label).Disabled(disabled)
				if !disabled {
					row.Style(style.Hover(style.Background(k.Hover)))
					row.OnClick(func() {
						a.composer.insertOpen = false
						if it.close != "" {
							a.wrapSelection(it.open, it.close)
						} else {
							a.insertScript(it.open)
						}
						a.bump()
					})
				}
				row.Children(func() {
					color := k.Text
					if disabled {
						color = k.Text3
					}
					ui.Text(it.label).Style(style.TextColor(color), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					hint := it.hint
					if hint == "" {
						hint = it.open
					}
					ui.Text(hint).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.SingleLine(true))
				})
			}
			section(i18n.T("Pauses"))
			for _, it := range pauseItems() {
				item(it, false)
			}
			section(i18n.T("Delivery"))
			for _, it := range deliveryItems() {
				item(it, (it.key == "slow" || it.key == "fast") && !tr.Speed)
			}
			item(insertItem{key: "say", label: i18n.T("Pronounce as"), open: "[[", close: "|]]", hint: "[[word|say]]"}, false)
			section(i18n.T("Expressions"))
			if !tr.NonVerbal {
				ui.Text(i18n.T("%s cannot voice expressions; they are left out.", a.preset().Label)).
					Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.Padding(0, px(t, sp2), px(t, 4)))
			}
			ui.ScrollView().Style(style.MaxHeight(px(t, 220))).Children(func() {
				ui.Column().Children(func() {
					for _, tag := range markup.DefaultNonVerbal {
						item(insertItem{key: tag, label: nonVerbalLabel(tag), open: "[" + tag + "]", nonVerbal: true}, !tr.NonVerbal)
					}
				})
			})
		})
	})
}

// languageSupport lists the language codes the model speaks, and maps a
// code to the value its language parameter takes. all is true when every
// language is offered (a custom model).
func languageSupport(p catalog.Entry) (codes []string, value func(code string) string, all bool) {
	value = func(code string) string { return code }
	switch {
	case p.ID == "custom":
		return nil, value, true
	case len(p.Languages) == 0 && p.Family == "omnivoice":
		return lang.OmniVoiceCodes(), value, false
	}
	byCode := map[string]string{}
	for _, l := range p.Languages {
		codes = append(codes, l.Code)
		byCode[l.Code] = l.Value
	}
	value = func(code string) string {
		if v := byCode[code]; v != "" {
			return v
		}
		return code
	}
	return codes, value, false
}

// languageLabel shows the form's language: flag and name, or Auto.
func (a *app) languageLabel() string {
	if a.language == "" {
		return i18n.T("Auto-detect")
	}
	p := a.preset()
	code := a.language
	for _, l := range p.Languages {
		if l.Value == a.language {
			code = l.Code
		}
	}
	if l, ok := lang.Lookup(code); ok {
		name := l.NameIn(i18n.Locale())
		if f := l.Flag(); f != "" {
			name = f + " " + name
		}
		return name
	}
	return a.language
}

// languageChosen sets the language and remembers it among the recent ones.
func (a *app) languageChosen(code, value string) {
	a.language = value
	r := a.recentLangs[:]
	r = slices.DeleteFunc(slices.Clone(r), func(s string) bool { return s == code || s == "" })
	r = append([]string{code}, r...)
	for i := range a.recentLangs {
		a.recentLangs[i] = ""
		if i < len(r) {
			a.recentLangs[i] = r[i]
		}
	}
	a.composer.langOpen = false
}

// languagePicker is the language button and its searchable list.
func (a *app) languagePicker() {
	c := ui.Current()
	t := curTheme(c)
	p := a.preset()
	if !p.Has(catalog.CapLanguage) && p.ID != "custom" {
		return
	}
	btn := dropButton(icons.Global, a.languageLabel()).Tooltip(i18n.T("Language of the script"))
	btn.OnClick(func() {
		defer a.bump()
		a.composer.langOpen = !a.composer.langOpen
	})
	ui.Popover(btn, usePtr(a, &a.composer.langOpen), func(panel ui.Element) {
		panel.Style(popoverMotion())
		codes, valueOf, all := languageSupport(p)
		var langs []lang.Language
		if q := strings.TrimSpace(a.composer.langQuery); q != "" {
			langs = lang.Search(q)
		} else {
			langs = lang.All()
		}
		opts := lang.Annotate(langs, codes)
		if all {
			for i := range opts {
				opts[i].Supported, opts[i].ModelCode = true, opts[i].Code
			}
		}
		// What the model speaks first.
		slices.SortStableFunc(opts, func(x, y lang.Option) int {
			switch {
			case x.Supported == y.Supported:
				return 0
			case x.Supported:
				return -1
			}
			return 1
		})
		ui.Column().Key("lang-picker").Style(style.Width(px(t, 320)), style.Gap(px(t, 6)), style.Padding(px(t, 6))).Children(func() {
			uiTextInput(usePtr(a, &a.composer.langQuery)).Placeholder(i18n.T("Search 650 languages")).Key("lang-search").Label(i18n.T("Search languages")).Style(searchInputRadius(t))
			ui.Row().Style(style.Gap(px(t, 6)), style.Wrap(true)).Children(func() {
				uiButton(i18n.T("Auto-detect")).Key("lang-auto").OnClick(func() {
					defer a.bump()
					a.language = ""
					a.composer.langOpen = false
				})
				for _, code := range a.recentLangs {
					if code == "" {
						continue
					}
					l, ok := lang.Lookup(code)
					if !ok {
						continue
					}
					mc, supported := lang.Match(codes, code)
					if all {
						mc, supported = code, true
					}
					if !supported {
						continue
					}
					uiButton(strings.TrimSpace(l.Flag() + " " + l.NameIn(i18n.Locale()))).Key("lang-recent-" + code).OnClick(func() {
						defer a.bump()
						a.languageChosen(code, valueOf(mc))
					})
				}
			})
			ui.List(opts, func(o lang.Option) string { return o.Code }, func(o lang.Option, _ ui.ListRow) {
				row := ui.ButtonBase().Key("lang-"+o.Code).Style(style.Padding(px(t, 4), px(t, 8)), style.Radius(px(t, radiusTag))).Disabled(!o.Supported).
					Label(o.NameIn(i18n.Locale()))
				if o.Supported {
					row.Style(style.Hover(style.Background(style.Palette.SurfaceHover)))
					row.OnClick(func() {
						a.languageChosen(o.Code, valueOf(o.ModelCode))
						a.bump()
					})
				}
				row.Children(func() {
					muted := style.Palette.TextMuted
					text := style.Palette.Text
					if !o.Supported {
						text = muted
					}
					ui.Text(o.Flag()).Style(style.Width(px(t, 22)))
					ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						name := o.NameIn(i18n.Locale())
						if o.Native != "" && o.Native != name {
							name += " · " + o.Native
						}
						ui.Text(name).Style(style.TextColor(text), style.SingleLine(true), style.Ellipsis("…"))
						if !o.Supported {
							ui.Text(i18n.T("Not supported by %s", modelRef(p))).Style(style.FontSize(px(t, 11)), style.TextColor(muted), style.SingleLine(true), style.Ellipsis("…"))
						}
					})
					ui.Text(o.Code).Style(style.FontSize(px(t, 11)), style.TextColor(muted))
				})
			})
		})
	})
}

// tierSteps are the performance tiers' steps of a model recommending rec,
// in the Segmented's order (services.StepTiers).
func tierSteps(rec catalog.Params) []float64 {
	def := 0
	if rec.Steps != nil {
		def = *rec.Steps
	}
	t := services.StepTiers(def)
	return []float64{float64(t[0]), float64(t[1]), float64(t[2])}
}
