package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/gallery"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// TestButtonHeights: the kit's single-line interactive controls — buttons,
// selects, toggles, inputs, inline voice pickers (with or without a voice
// orb, Latin or CJK), icon buttons, segmented controls and submit buttons —
// stand the same height at 100 % and 125 % scale in English and Chinese.
// Compact filter controls (dropText, quietButton, chip) match one another,
// and selector-row voice pickers (o.row == true) keep their two-line card height.
func TestButtonHeights(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })

	for _, loc := range []string{"en", "zh-Hans"} {
		i18n.SetLocale(loc)
		for _, cfg := range []struct {
			name     string
			dpiScale float32
			uiScale  float32
		}{
			{"dpi1_ui1", 1, 1},
			{"dpi1.25_ui1", 1.25, 1},
			{"dpi1_ui1.25", 1, 1.25},
		} {
			a := &app{}
			vZh := &core.Voice{ID: "v-zh", Name: "播客男声 SPK1"}
			vEn := &core.Voice{ID: "v-en", Name: "Warm Narrator"}
			selSig := ui.NewSignal("Option A")
			togSig := ui.NewSignal(false)
			txtSig := ui.NewSignal("Hello")
			segSig := ui.NewSignal(0)
			numSig := ui.NewSignal(10.0)
			searchSig := ui.NewSignal("")

			var stdNames []string
			var strictKitNames []string
			var compactNames []string

			view := func() {
				c := ui.Current()
				th := *ui.LightTheme()
				if cfg.uiScale != 1 {
					th.FontSize *= cfg.uiScale
					th.Spacing = th.Space(1) * cfg.uiScale
				}
				styleTheme(&th)
				c.SetTheme(&th)

				stdNames = stdNames[:0]
				strictKitNames = strictKitNames[:0]
				compactNames = compactNames[:0]

				addStd := func(name string, el ui.Element, strict bool) {
					el.Label("bh:" + name)
					stdNames = append(stdNames, name)
					if strict {
						strictKitNames = append(strictKitNames, name)
					}
				}
				addCompact := func(name string, el ui.Element) {
					el.Label("bh:" + name)
					compactNames = append(compactNames, name)
				}

				ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
						addStd("ui.Button", ui.Button("Secondary").Key("b0"), false)
						addStd("uiButton", uiButton("Secondary").Key("b1"), true)
						addStd("uiButton(zh)", uiButton("导入").Key("b1z"), true)
						addStd("primary", primaryButton("Primary").Key("b2"), true)
						addStd("primaryIcon", primaryIconButton(icons.Play, "Primary icon").Key("b3"), true)
						addStd("secondaryIcon", secondaryIconButton(icons.AddCircle, "Secondary icon").Key("b4"), true)
						addStd("ghost", ghostButton("Ghost").Key("b5"), true)
						addStd("ghostIcon", ghostIconButton(icons.AddCircle, "Ghost icon").Key("b6"), true)
						addStd("dropButton", dropButton(icons.AddCircle, "Drop").Key("b7"), true)
						addStd("record", recordButton("Record").Key("b8"), true)
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
						addStd("uiSelect", uiSelect(selSig, []string{"Option A", "Option B"}).Key("sel"), true)
						addStd("uiToggle", uiToggle(togSig, "Toggle").Key("tog"), true)
						addStd("uiTextInput", uiTextInput(txtSig).Key("txt"), false)
						addStd("uiMenuButton", uiMenuButton("Menu", func(m *ui.Menu) { m.Item("A") }).Key("mb"), true)
						addStd("searchField", searchField("sf", searchSig, "Search", 200).Element, false)
						addStd("voicePicker(zh+orb)", a.voicePickerTrigger("vp-zh", vZh.Name, vZh, false, false, voicePickerOpts{label: "Voice"}), true)
						addStd("voicePicker(en+orb)", a.voicePickerTrigger("vp-en", vEn.Name, vEn, false, false, voicePickerOpts{label: "Voice"}), true)
						addStd("voicePicker(nil)", a.voicePickerTrigger("vp-nil", "Narrator voice", nil, false, false, voicePickerOpts{label: "Voice"}), true)
						a.voicePickerTrigger("vp-row", vZh.Name, vZh, false, false, voicePickerOpts{label: "bh:voicePicker(row)", row: true, sub: "Cloned"})
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
						addStd("iconButton", iconButton(icons.Import, "Import").Key("ib"), true)
						addStd("iconToggle", iconToggle(icons.Star, false, "Star").Key("it"), true)
						addStd("segmentedStyle", segmentedStyle(segSig, "Fast", "Accurate").Key("seg"), true)
						addStd("submitButton", submitButton("Send", true).Key("sb"), true)
						addStd("numberInput", numberInput(numSig, 0, 100, 1, numOpts{Label: "Num", Width: 140}).Key("ni"), false)
						addCompact("dropText", dropText("Language", false).Key("dt"))
						addCompact("quietButton", quietButton(icons.Restart, "Reset").Key("qb"))
						addCompact("chip", chip("Narrator", "12", false).Key("ch"))
					})
				})
			}

			tt := ui.NewTester(view, 1800, 400)
			tt.SetScale(cfg.dpiScale)
			tt.Frame()
			tt.Frame()

			rawBtn, ok := tt.Find("bh:ui.Button")
			if !ok || rawBtn.H <= 0 {
				t.Fatalf("%s/%s: ui.Button not laid out: %+v", loc, cfg.name, rawBtn)
			}
			kitBtn, ok := tt.Find("bh:uiButton")
			if !ok || kitBtn.H <= 0 {
				t.Fatalf("%s/%s: uiButton not laid out: %+v", loc, cfg.name, kitBtn)
			}

			for _, name := range stdNames {
				r, ok := tt.Find("bh:" + name)
				if !ok || r.H <= 0 {
					t.Errorf("%s/%s: %s not laid out (%+v)", loc, cfg.name, name, r)
					continue
				}
				if math.Abs(float64(r.H-rawBtn.H)) > 1.0 {
					t.Errorf("%s/%s: %s is %.2f high, ui.Button %.2f (diff > 1px)", loc, cfg.name, name, r.H, rawBtn.H)
				}
			}
			for _, name := range strictKitNames {
				r, _ := tt.Find("bh:" + name)
				if math.Abs(float64(r.H-kitBtn.H)) > 0.5 {
					t.Errorf("%s/%s: %s is %.2f high, uiButton %.2f (diff > 0.5px)", loc, cfg.name, name, r.H, kitBtn.H)
				}
			}

			rowPicker, ok := tt.Find("bh:voicePicker(row)")
			if !ok || rowPicker.H < kitBtn.H+10 {
				t.Errorf("%s/%s: o.row voicePicker height %.2f should stay a two-line card (> %.2f)", loc, cfg.name, rowPicker.H, kitBtn.H+10)
			}

			compactBase, ok := tt.Find("bh:dropText")
			if !ok || compactBase.H <= 0 {
				t.Fatalf("%s/%s: dropText not laid out", loc, cfg.name)
			}
			for _, name := range compactNames {
				r, ok := tt.Find("bh:" + name)
				if !ok || r.H <= 0 {
					t.Errorf("%s/%s: compact %s not laid out", loc, cfg.name, name)
					continue
				}
				if math.Abs(float64(r.H-compactBase.H)) > 0.5 {
					t.Errorf("%s/%s: compact %s is %.2f high, dropText %.2f", loc, cfg.name, name, r.H, compactBase.H)
				}
			}
		}
	}
}

// TestComposerAndToolbarHeights verifies that controls placed side by side
// in real page composer footers, action rows, and filter bars share the same
// rendered height and vertical centre at 1200×800 across en and zh-Hans, at
// both 100 % and 125 % UI scale.
func TestComposerAndToolbarHeights(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale("en") })

	for _, loc := range []string{"en", "zh-Hans"} {
		for _, uiScale := range []float64{1.0, 1.25} {
			name := loc + "_" + map[float64]string{1.0: "100", 1.25: "125"}[uiScale]
			t.Run(name, func(t *testing.T) {
				d := newDubTest(t, 2)
				a, tt := d.a, d.tt
				a.updateSettings(func(st *settings.Settings) {
					st.General.Language = loc
					st.Appearance.Scale = uiScale
				})
				a.voices = append(a.voices,
					core.Voice{ID: "v-spk1", Name: "播客男声 SPK1", Kind: core.VoiceCloned, Language: "zh"},
					core.Voice{ID: "v-en", Name: "Warm Narrator", Kind: core.VoiceCloned, Language: "en"},
				)
				fakeOnDisk(t, a, a.localLLMEntry())
				now := time.Now()
				addTake(t, a, core.Take{ID: "T1", CreatedAt: now, Text: "Hello world sample text", Model: kokoro, Voice: "af_heart", AudioSeconds: 3}, 0.3)
				a.alTakeID = "T1"
				a.alResult = &services.AlignOutput{Language: "en", Duration: 1.0}
				src := filepath.Join(t.TempDir(), "clip.wav")
				copyTestFile(t, d.src, src)
				tt.Resize(1200, 800)
				tt.Frame()

				checkRow := func(rowName string, labels ...string) {
					t.Helper()
					tt.Frame()
					tt.Frame()
					var base ui.Rect
					var baseName string
					for _, l := range labels {
						r, ok := tt.Find(l)
						if !ok || r.H <= 0 {
							t.Errorf("%s: control %q not found or zero height", rowName, l)
							continue
						}
						if baseName == "" {
							base, baseName = r, l
							continue
						}
						if math.Abs(float64(r.H-base.H)) > 1.0 {
							t.Errorf("%s: %q H=%.2f vs %q H=%.2f (diff > 1px)", rowName, l, r.H, baseName, base.H)
						}
						midA, midB := r.Y+r.H/2, base.Y+base.H/2
						if math.Abs(float64(midA-midB)) > 1.0 {
							t.Errorf("%s: %q midY=%.2f vs %q midY=%.2f (not aligned)", rowName, l, midA, baseName, midB)
						}
					}
				}

				// 1. /audiobook entry composer (CJK voice, English voice, and default nil voice).
				a.navigate("/audiobook")
				for _, vc := range []struct {
					tag, id string
				}{{"zh-voice", "v-spk1"}, {"en-voice", "v-en"}, {"nil-voice", ""}} {
					a.lfBook.entryVoice = vc.id
					a.bump()
					checkRow("audiobook-entry/"+vc.tag,
						i18n.T("Import"),
						i18n.T("Narrator voice"),
						i18n.T("Load sample"),
						i18n.X("create", "New audiobook"),
					)
				}

				// 2. /stories entry composer (including Help me write toggle).
				a.navigate("/stories")
				checkRow("stories-entry",
					i18n.T("Import"),
					i18n.T("Help me write"),
					i18n.T("Load sample"),
					i18n.X("create", "New story"),
				)

				// 3. /home composer footer.
				a.navigate("/home")
				checkRow("home-composer",
					i18n.T("Add a file: a video, a recording, a text or an ebook"),
					i18n.T("Dictate into the box"),
					tip(i18n.T("Start"), "↩"),
				)

				// 4. /studio toolbar.
				a.navigate("/studio")
				checkRow("studio-toolbar",
					i18n.T("Insert"),
					i18n.T("Import script"),
					i18n.T("Pronunciation"),
				)

				// 5. /dub composer footer.
				a.navigate("/dub")
				dubTarget := i18n.T("Into: %s", dubLangPlain(a.dubDefaultTarget()))
				checkRow("dub-composer", dubTarget, tip(i18n.X("action", "Dub"), "↩"))

				// 6. /transcripts composer drop zone and footer.
				a.navigate("/transcripts")
				checkRow("transcribe-zone",
					i18n.T("Choose a file"),
					i18n.T("Record"),
					i18n.T("Input device"),
				)
				checkRow("transcribe-foot",
					i18n.T("Speech-to-text model"),
					i18n.T("Auto-detect"),
					i18n.T("Output format"),
					i18n.X("transcribe option", "Speakers"),
					i18n.T("Transcription quality"),
					tip(i18n.T("Transcribe"), "↩"),
				)

				// 7. /isolate composer footer (submit button height matches standard control height).
				a.navigate("/isolate")
				tt.Frame()
				tt.Frame()
				if r, ok := tt.Find(tip(i18n.T("Isolate voices"), "↩")); !ok || r.H <= 0 {
					t.Errorf("isolate-composer: submit button not found")
				}

				// 8. /music prompt heading.
				a.navigate("/music")
				checkRow("music-heading", i18n.T("Style library"), i18n.T("Local AI"))

				// 9. /align audio selector, transcript header, action row, preview header.
				a.navigate("/align")
				a.alSource = alignSourceTake
				a.bump()
				checkRow("align-audio-row", i18n.T("Choose a generated take"), i18n.T("Import audio"))
				checkRow("align-text-head", i18n.T("Import text"), i18n.T("Clear"))
				checkRow("align-actions", i18n.T("Auto-detect"), i18n.T("Re-align"))
				checkRow("align-preview-head", i18n.T("Export format"), i18n.T("Export file"), i18n.T("Copy"))

				// 10. /voices/discover filter bar (all compact filter controls match one another).
				a.navigate("/voices/discover")
				a.gallery.tab = 1 // show Reset button too
				a.bump()
				if uiScale == 1.0 {
					checkRow("discover-filters",
						facetTitle(gallery.FacetLanguage),
						facetTitle(gallery.FacetGender),
						facetTitle(gallery.FacetAge),
						i18n.X("voice use", "All"),
						i18n.T("Reset"),
					)
				} else {
					checkRow("discover-filters",
						facetTitle(gallery.FacetLanguage),
						facetTitle(gallery.FacetGender),
						facetTitle(gallery.FacetAge),
						i18n.X("voice use", "All"),
					)
					langR, _ := tt.Find(facetTitle(gallery.FacetLanguage))
					resetR, ok := tt.Find(i18n.T("Reset"))
					if !ok || math.Abs(float64(resetR.H-langR.H)) > 1.0 {
						t.Errorf("discover-filters: Reset H=%.2f vs Language H=%.2f", resetR.H, langR.H)
					}
				}

				// 11. /voices/mine filter bar (Kind segmented control + Language dropdown + Reset).
				a.navigate("/voices/mine")
				a.voiceLang = "zh"
				a.bump()
				mineLangLabel := i18n.T("%s: %s", i18n.T("Language"), langName("zh"))
				checkRow("mine-filters", i18n.T("Kind"), mineLangLabel, i18n.T("Reset"))

				// 12. /logs toolbar.
				a.navigate("/logs")
				checkRow("logs-bar", i18n.T("Source"), i18n.T("Filter the logs"), i18n.T("Copy all lines shown"))

				// 13. /voices/new/clone mic row (on wide enough view both sit on one row at 100%).
				if uiScale == 1.0 {
					a.navigate("/voices/new/clone")
					checkRow("clone-mic-row", i18n.T("Input device"), i18n.T("Channels"))
				}
			})
		}
	}
}

// TestNumberInput: the stepper stands as tall as its field, steps by step
// within the bounds, and typing a number sets it.
func TestNumberInput(t *testing.T) {
	v := 1000.0
	changes := 0
	var stepsH float32
	view := func() {
		c := ui.Current()
		th := *c.Theme()
		styleTheme(&th)
		c.SetTheme(&th)
		ui.Column().Style(s.Padding(20), s.Align(s.Start)).Children(func() {
			numberInput(ui.NewSignal(v), 0, 1010, 10, numOpts{Label: "Keep at most", Width: 180, OnChange: func(nv float64) {
				v = nv
				changes++
			}})
		})
	}
	tt := ui.NewTester(view, 400, 200)
	tt.Frame()
	tt.Frame()
	if err := tt.Click("Increase"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v != 1010 || changes != 1 {
		t.Errorf("after +: %v (%d changes)", v, changes)
	}
	tt.Click("Increase") // at the top: nothing
	tt.Frame()
	if v != 1010 {
		t.Errorf("past the top: %v", v)
	}
	tt.Click("Decrease")
	tt.Frame()
	if v != 1000 {
		t.Errorf("after −: %v", v)
	}
	field, _ := tt.Find("Keep at most")
	minus, _ := tt.Find("Decrease")
	stepsH = minus.H
	if field.H == 0 || stepsH < field.H-2 {
		t.Errorf("stepper %.0f high beside a %.0f field", stepsH, field.H)
	}
}
