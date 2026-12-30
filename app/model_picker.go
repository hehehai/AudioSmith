package main

// The model picker the creation pages share (Studio, Stories, Audiobook,
// Dub, Design): the chosen model by its friendly name with its one-line
// description (thread #45: the family, version and size only in the
// tooltip); a list with a search field, the page's recommended models
// first (the catalogue's presets for the interface's language, thread
// #41), each with up to three tags and a speed and a quality hint, and the
// others behind "Show all models", where the ones that cannot do the
// page's job are greyed out with the reason. Removed models
// (models_removed.go) are never offered.

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
)

// modelPickerState is the pickers' view state, by picker key.
type modelPickerState struct {
	pickerOpen map[string]bool
	pickerAll  map[string]bool // "Show all models" open (remembered while the app runs)
	pickerFind map[string]string
}

// pickerOpts tunes a picker.
type pickerOpts struct {
	Locked bool
	Custom bool // offer a custom Hugging Face repo (the Studio)
	// Only, when set, is the list (Design: the models that design);
	// otherwise every speech model is offered.
	Only []catalog.Entry
	// Dialogue, when set (Stories), adds the whole-dialogue models
	// (model_picker_dialogue.go).
	Dialogue *pickerDialogue
	// Row draws it as a selector row, with › (Text to speech, 0.5 F3).
	Row bool
	// Langs are the content's languages ("" unknown) and Uses what it
	// calls for: the recommended models then speak them, and the uses'
	// models lead (catalog.RecommendedFor, thread #167).
	Langs []string
	Uses  []catalog.Use
	// Characters adds the Japanese character voices of VOICEVOX and
	// AivisSpeech (voicevox_view.go: the Studio), or how to get them.
	Characters bool
}

// whyNotFor says why model e cannot do workflow w ("" = it can).
func whyNotFor(e catalog.Entry, w catalog.Workflow) string {
	switch w {
	case catalog.WorkflowDub:
		if !e.Has(catalog.CapClone) {
			return i18n.T("Can't clone: the dub won't sound like the speakers")
		}
	case catalog.WorkflowDesign:
		if !e.Has(catalog.CapDesign) {
			return i18n.T("Can't design voices from a description")
		}
	case catalog.WorkflowStory, catalog.WorkflowAudiobook:
		if e.NeedsReference {
			return i18n.T("Only clones: every voice must be a cloned one")
		}
	}
	return ""
}

// englishOnly reports whether e speaks only English (Kokoro without its
// hidden Chinese voices, Chatterbox Turbo), for a hint in other languages.
func englishOnly(e catalog.Entry) bool {
	p, _ := catalog.PresetFor(e.ID)
	langs := 0
	for _, l := range e.Languages {
		base := catalog.BaseLanguage(l.Code)
		if slices.Contains(p.HideLanguages, base) {
			continue
		}
		if base != "en" {
			return false
		}
		langs++
	}
	return langs > 0 || len(p.Languages) == 1 && p.Languages[0] == "en"
}

// soleLanguage is the language (base code) of a model that speaks only
// one other than English (Irodori-TTS: "ja", thread #170); "" otherwise.
// Its previews, designs and references are in that language.
func soleLanguage(e catalog.Entry) string {
	if len(e.Languages) != 1 {
		return ""
	}
	if l := catalog.BaseLanguage(e.Languages[0].Code); l != "en" {
		return l
	}
	return ""
}

// languageNote warns about a model for the interface's language: one the
// evaluation found unusable in it (Kokoro's Chinese), or one that speaks
// only English or only another language; "" when it is fine.
func languageNote(e catalog.Entry) string {
	base := catalog.BaseLanguage(i18n.Locale())
	if l := soleLanguage(e); l == "ja" && base != "ja" {
		return i18n.T("Japanese only")
	}
	if base == "en" {
		return ""
	}
	if p, ok := catalog.PresetFor(e.ID); ok && slices.Contains(p.HideLanguages, base) {
		name := base
		if l, ok := lang.Lookup(base); ok {
			name = l.NameIn(i18n.Locale())
		}
		return i18n.T("Not for %s", name)
	}
	if englishOnly(e) {
		return i18n.T("English only")
	}
	return ""
}

// ratingDots is a 1–3 hint as dots: ●●○.
func ratingDots(n int) string {
	n = min(max(n, 0), 3)
	return strings.Repeat("●", n) + strings.Repeat("○", 3-n)
}

// pickerTags are the tags a picker row shows: at most two, leaving out
// Fast and High quality where the speed and quality dots say it.

// modelShortLabel is a model's concise technical name for pickers and
// selects ("" for custom entries or when it already matches DisplayName).
func modelShortLabel(e catalog.Entry) string {
	if e.ID == "custom" {
		return ""
	}
	short := e.ShortLabel()
	if short == "" || strings.EqualFold(short, e.DisplayName()) {
		return ""
	}
	return short
}

// modelSelectLabel formats a model option for a single-line select:
// "DisplayName · ShortLabel", or DisplayName alone when no distinct
// short label applies.
func modelSelectLabel(e catalog.Entry) string {
	if short := modelShortLabel(e); short != "" {
		return e.DisplayName() + " · " + short
	}
	return e.DisplayName()
}

// modelTip is a model's technical identity, for a tooltip: "Qwen3-TTS
// 0.6B CustomVoice · 8bit · ≈ 2 GB · Apache 2.0".
func modelTip(e catalog.Entry) string {
	if e.ID == "custom" {
		return e.DisplayName()
	}
	return e.TechnicalSummary()
}

// modelPicker is the picker for workflow w; set receives the model chosen
// key must be unique on the page.
func (a *app) modelPicker(key string, w catalog.Workflow, cur catalog.Entry, set func(catalog.Entry), o pickerOpts) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if a.pickerOpen == nil {
		a.pickerOpen, a.pickerAll, a.pickerFind = map[string]bool{}, map[string]bool{}, map[string]string{}
	}
	lang := i18n.Locale()
	recs := catalog.Builtin().RecommendedFor(w, lang, o.Langs, o.Uses...)
	if o.Only != nil {
		recs = slices.DeleteFunc(recs, func(e catalog.Entry) bool {
			return !slices.ContainsFunc(o.Only, func(x catalog.Entry) bool { return x.ID == e.ID })
		})
	}
	isRec := func(e catalog.Entry) bool {
		return slices.ContainsFunc(recs, func(x catalog.Entry) bool { return x.ID == e.ID })
	}
	label, short, about, tip, rec := cur.DisplayName(), modelShortLabel(cur), cur.Description(), modelTip(cur), isRec(cur)
	if dl := o.Dialogue; dl != nil && dl.On {
		// Whole dialogue: the dialogue model, then the story's own model,
		// which reads the narration and the lines it does not say clearly.
		restFor := dl.texts().restFor
		label, short, about, rec = dl.Cur.DisplayName(), modelShortLabel(dl.Cur), restFor(cur.DisplayName()), false
		tip = modelTip(dl.Cur) + "\n" + restFor(modelTip(cur))
	}
	btn := ui.ButtonBase().Key(key).Style(s.Padding(px(t, 6), px(t, 10)), s.Gap(px(t, sp2)), s.Radius(px(t, radiusControl)), s.Background(s.Palette.
		Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Align(s.Center)).Label(i18n.T("Model")).Tooltip(tip).Disabled(o.Locked)
	if !o.Locked {
		btn.Style(s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	btn.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
			ui.Row().Style(s.Wrap(true), s.GapX(px(t, 6)), s.GapY(px(t, 2)), s.Align(s.Center)).Children(func() {
				ui.Text(label).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
				if rec {
					ui.Text(i18n.T("Recommended")).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.AccentInk), s.Padding(px(t, 1), px(t, 5)), s.Radius(px(t, radiusTag)), s.Background(k.AccentSoft), s.SingleLine(true), s.NoShrink(true))
				}
			})
			if short != "" {
				ui.Text(short).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			}
			if about != "" {
				ui.Text(about).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text2), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			}
		})
		chev := icons.AltArrowDown
		if o.Row {
			chev = icons.AltArrowRight
		}
		ui.Icon(chev.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Text2), s.NoShrink(true))
	})
	openSig := bindPopoverOpen(btn, a.pickerOpen[key] && !o.Locked, func(next bool) {
		a.pickerOpen[key] = next
		a.pickerFind[key] = ""
	}, func() {
		a.pickerOpen[key] = false
	})
	fitPopover(btn, openSig, 0, func() { // popover_fit.go: never past the window
		a.pickerList(key, openSig, w, cur, recs, set, o)
	})
}

// pickerList is the picker's popover: recommended, then all the others.
func (a *app) pickerList(key string, openSig *ui.Signal[bool], w catalog.Workflow, cur catalog.Entry, recs []catalog.Entry, set func(catalog.Entry), o pickerOpts) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	pick := func(e catalog.Entry) {
		a.pickerOpen[key] = false
		openSig.Set(false)
		if e.ID != cur.ID || e.ID == "custom" {
			set(e)
		}
		a.bump()
	}
	others := pickerOthers(w, recs, o)
	findSig := ui.NewSignal(a.pickerFind[key])
	all := ui.NewSignal(a.pickerAll[key] || len(recs) == 0)
	ui.Row().Key(key+"-find").Style(s.Width(px(t, 340)), s.NoShrink(true), s.Padding(px(t, 6), px(t, 6), 0)).Children(func() {
		searchField(key+"-search", findSig, i18n.T("Search models"), 0).Label(i18n.T("Search models"))
	})
	// The list scrolls under the search field, in what the panel leaves it
	// (the room beside the button, fitPopover).
	ui.ScrollView().Key(key+"-scroll").Style(s.MaxHeight(func() float32 { return max(px(t, 220), c.Size().Get().Height*0.7-px(t, 40)) }), s.MinHeight(0), s.Shrink(1)).Children(func() {
		ui.Column().Key(key+"-list").Style(s.Width(px(t, 340)), s.Gap(px(t, 2)), s.Padding(px(t, 6))).Children(func() {
			ui.Dynamic(func() {
				find := findSig.Get()
				a.pickerFind[key] = find
				if strings.TrimSpace(find) != "" {
					// Searching: every match in one list, friendly or technical.
					n := 0
					for _, e := range append(slices.Clone(recs), others...) {
						if !e.Matches(find) {
							continue
						}
						n++
						a.pickerEntryRow(e, cur, w, pick)
					}
					if o.Dialogue != nil {
						n += a.pickerDialogueRows(key, o.Dialogue, find, func() {
							a.pickerOpen[key] = false
							openSig.Set(false)
							a.bump()
						})
					}
					if o.Characters {
						n += a.characterPickerRows(cur, find, pick)
					}
					if n == 0 {
						ui.Text(i18n.T("No model matches")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.Padding(px(t, 6), px(t, sp2)))
					}
					return
				}
				if len(recs) > 0 {
					head := i18n.T("Recommended")
					if o.Dialogue != nil && o.Dialogue.On {
						head = o.Dialogue.texts().restHead
					}
					ui.Text(head).Style(s.FontSize(px(t, fsMicro)), s.FontWeight(600), s.TextColor(k.Text3), s.Padding(px(t, 4), px(t, sp2), px(t, 2)))
					for _, e := range recs {
						a.pickerRow(e, cur, e.Description(), "", true, pick)
					}
				}
				if o.Dialogue != nil {
					ui.Divider()
					a.pickerDialogueRows(key, o.Dialogue, "", func() {
						a.pickerOpen[key] = false
						openSig.Set(false)
						a.bump()
					})
				}
				if len(others) == 0 && !o.Custom {
					return
				}
				if len(recs) > 0 {
					ui.Divider()
					a.pickerAllToggle(key, len(others), all)
				}
				initCollapseState(all)
				ui.Show(all, func() {
					ui.Column().Style(s.Gap(px(t, 2)), s.NoShrink(true), collapseMotion(a, all)).Children(func() {
						for _, e := range others {
							a.pickerEntryRow(e, cur, w, pick)
						}
						if o.Characters {
							a.characterPickerRows(cur, "", pick)
						}
						if o.Custom {
							custom := catalog.Custom("")
							a.pickerRow(custom, cur, i18n.T("Any speech model on Hugging Face that the engine can load (type its repo)."), "", true, pick)
						}
					})
				})
			})
		})
	})
}

// pickerOthers are the picker's models besides recs (o.Only, else every
// TTS model; Design: only those that design), those that can do w first.
func pickerOthers(w catalog.Workflow, recs []catalog.Entry, o pickerOpts) []catalog.Entry {
	others := o.Only
	if others == nil {
		others = catalog.Builtin().ForTask(catalog.TaskTTS)
	}
	others = slices.DeleteFunc(slices.Clone(others), func(e catalog.Entry) bool {
		return slices.ContainsFunc(recs, func(x catalog.Entry) bool { return x.ID == e.ID })
	})
	if o.Only == nil && w == catalog.WorkflowDesign {
		// Design lists only what designs.
		others = slices.DeleteFunc(others, func(e catalog.Entry) bool { return whyNotFor(e, w) != "" })
	}
	// The ones that can do the job first.
	slices.SortStableFunc(others, func(x, y catalog.Entry) int {
		xn, yn := whyNotFor(x, w) != "", whyNotFor(y, w) != ""
		switch {
		case xn == yn:
			return 0
		case yn:
			return -1
		}
		return 1
	})
	return others
}

// pickerEntryRow is model e's row for workflow w: why it can't do w, or
// a note on its languages.
func (a *app) pickerEntryRow(e, cur catalog.Entry, w catalog.Workflow, pick func(catalog.Entry)) {
	why := whyNotFor(e, w)
	note := ""
	if why == "" {
		note = languageNote(e)
	}
	a.pickerRow(e, cur, e.Description(), firstOf(why, note), why == "", pick)
}

// pickerAllToggle expands only the extra rows under the recommended ones.
func (a *app) pickerAllToggle(key string, n int, all *ui.Signal[bool]) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	label := i18n.T("Show all models (%d)", n)
	tg := ui.ButtonBase().Key(key+"-all").Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, 6)), s.Align(s.Center)).Label(label)
	tg.Style(s.Hover(s.Background(k.Hover)))
	tg.OnClick(func() {
		a.pickerAll[key] = !all.Peek()
		all.Set(a.pickerAll[key])
	})
	tg.Children(func() {
		ui.Icon(icons.AltArrowRight.Linear).Style(
			s.Width(px(t, 14)),
			s.Height(px(t, 14)),
			s.TextColor(k.Text2),
			s.Rotate(func() float32 {
				if all.Get() {
					return 90
				}
				return 0
			}),
			chevronMotion(),
		)
		ui.Text(label).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2))
	})
}

// pickerRow is one model of the list: its friendly name and up to three
// tags ("non-commercial" first), one line about it (or why it can't be
// used, or a note), the speed and quality hint of a preset, and on the
// right ✓ for the chosen one or the download size of one not
// downloaded. Its tooltip names it technically.
func (a *app) pickerRow(e, cur catalog.Entry, about, note string, usable bool, pick func(catalog.Entry)) {
	chosen := e.ID == cur.ID && (e.ID != "custom" || cur.ID == "custom")
	a.pickerRowX(e, chosen, about, note, "", usable, pick)
}

// pickerRowX is pickerRow with chosen given, and facts (a dialogue
// model's memory and technical name) as its last line instead of the
// speed and quality hint.
func (a *app) pickerRowX(e catalog.Entry, chosen bool, about, note, facts string, usable bool, pick func(catalog.Entry)) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	name := e.DisplayName()
	b := ui.ButtonBase().Key("pm-"+e.ID).Style(s.Padding(px(t, 6), px(t, sp2)), s.Radius(px(t, radiusControl)), s.Gap(px(t, sp2)), s.Align(s.Center)).Label(name).Tooltip(modelTip(e)).Disabled(!usable)
	switch {
	case chosen:
		b.Style(s.Background(k.Pressed), s.Hover(s.Background(k.Pressed)))
	case usable:
		b.Style(s.Hover(s.Background(k.Hover)))
	}
	if usable {
		b.OnClick(func() {
			defer a.bump()
			pick(e)
		})
	}
	b.Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
			col := k.Text
			if !usable {
				col = k.Text3
			}
			ui.Row().Style(s.Wrap(true), s.GapX(px(t, 6)), s.GapY(px(t, 2)), s.Align(s.Center)).Children(func() {
				ui.Text(name).Style(s.TextColor(col), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
				pickerTags(e)
			})
			line, lineCol := about, k.Text2
			if note != "" {
				line = note
				if !usable {
					lineCol = k.Text2
				} else {
					lineCol = k.Text3
				}
			}
			if line != "" {
				ui.Text(line).Style(s.FontSize(px(t, fsMicro)), s.TextColor(lineCol), s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0))
			}
			short := modelShortLabel(e)
			var meta string
			switch {
			case facts != "":
				meta = facts
				if short != "" && !strings.Contains(facts, short) {
					meta = short + " · " + facts
				}
			default:
				var speed string
				if p, ok := catalog.PresetFor(e.ID); ok && usable && note == "" {
					speed = i18n.T("Speed %s · Quality %s", ratingDots(p.Speed), ratingDots(p.Quality))
				}
				switch {
				case short != "" && speed != "":
					meta = short + " · " + speed
				case short != "":
					meta = short
				default:
					meta = speed
				}
			}
			if meta != "" {
				ui.Text(meta).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
			}
		})
		switch {
		case chosen:
			iconMark(icons.CheckCircle, k.AccentInk, i18n.T("Chosen"))
		case e.ID != "custom":
			if ready, known := a.modelOnDisk(e); known && !ready {
				ui.Text(catalog.HumanSize(e.Size)).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true)).
					Tooltip(i18n.T("Not downloaded yet"))
			}
		}
	})
}

func pickerTags(e catalog.Entry) {
	tags := e.DisplayTags(0)
	if _, ok := catalog.PresetFor(e.ID); ok {
		tags = slices.DeleteFunc(tags, func(tg catalog.Tag) bool { return tg == catalog.TagFast || tg == catalog.TagQuality })
	}
	tagChips(tags[:min(len(tags), 2)])
}

// modelTags shows up to n of e's tags as chips (0 = all): Non-commercial
// in the warning colour.
func modelTags(e catalog.Entry, n int) { tagChips(e.DisplayTags(n)) }

func tagChips(tags []catalog.Tag) {
	for _, tg := range tags {
		ch := tagChip(tg.Label())
		if tg == catalog.TagNonCommercial {
			ch.Style(s.TextColor(s.Palette.Warning))
		}
	}
}

// modelRef names model e inside a sentence: its friendly name in quotes
// (“Standard voices” is not downloaded yet).
func modelRef(e catalog.Entry) string { return "“" + e.DisplayName() + "”" }

// modelSelect is a select of models by their friendly and concise
// technical names (its tooltip names the chosen one technically): cur
// may be outside models (then the select shows its label too).
func modelSelect(key string, cur catalog.Entry, models []catalog.Entry, label string, w float32, onChange func(catalog.Entry)) {
	names := make([]string, 0, len(models)+1)
	for _, e := range models {
		names = append(names, modelSelectLabel(e))
	}
	sel := modelSelectLabel(cur)
	if cur.ID == "" && len(models) > 0 {
		sel = names[0]
	}
	selSig := ui.NewSignal(sel)
	uiSelect(selSig, names).Key(key).Label(label).Style(s.Width(w)).Tooltip(modelTip(cur)).OnChange(func() {
		if i := slices.Index(names, selSig.Peek()); i >= 0 && models[i].ID != cur.ID && onChange != nil {
			onChange(models[i])
		}
	})
}

// modelRefID is modelRef of the catalogue model with id ("" when the
// catalogue has none): texts that suggest a model name it by its
// friendly name.
func modelRefID(id string) string {
	if e, ok := catalog.Builtin().ByID(id); ok {
		return modelRef(e)
	}
	return ""
}

// Models texts suggest by name.
const (
	idCustomVoice = "qwen3-tts-0.6b-customvoice-8bit"
	idVoiceDesign = "qwen3-tts-1.7b-voicedesign-4bit"
	idCloneHiFi   = "qwen3-tts-1.7b-base-8bit"
	idOmniVoice   = "omnivoice-bf16"
)
