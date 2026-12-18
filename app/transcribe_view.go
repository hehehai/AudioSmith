package main

// The Transcribe pages (/transcripts, /transcripts/{id}) and the
// composer's options: quality, the language button and the speakers
// toggle. The composer and the list, the open transcript and its
// segments are in transcribe_view_history.go, transcribe_view_detail.go
// and transcribe_view_segments.go.

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/settings"
)

var (
	transcribeIcon = icons.Subtitles
	micIcon        = icons.Microphone3
)

// clock shows seconds as "1:05" or "1:02:05".
func clock(s float64) string {
	n := int(max(s, 0))
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n/60%60, n%60)
	}
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// transcribePage is /transcripts (0.5 F2): the composer (a file, a
// recording; the language, speakers and quality), the run and the list
// of transcripts (transcribe_view_history.go). A row opens the transcript
// at /transcripts/{id}.
func (a *app) transcribePage() {
	c := ui.Current()
	t := c.Theme()
	a.trNarrow = a.pageWidth() < px(t, 560)
	a.trTight = a.pageWidth() < px(t, 760)
	head := pageHead{title: pageTitle("/transcripts"), count: listCount(len(a.trList), true), center: a.speechAlignTabs(0)}
	if len(a.trList) > 0 {
		head.search = &headSearch{key: "tr-search", value: &a.trQuery, placeholder: i18n.T("Search transcripts"), changed: a.searchTranscripts}
	}
	head.tools = func(bool) {
		if len(a.trList) > 0 {
			iconButton(icons.Export, i18n.T("Export all")).Tooltip(i18n.T("Every transcript in one text file")).OnClick(func() {
				defer a.bump()
				a.exportAllTranscripts()
			})
		}
	}
	pageHeaderBar(head)
	a.trListView(func() {
		a.trNeedNotice()
		a.trComposer()
		a.transcriptStatus()
	})
}

// transcriptPage is /transcripts/{id}: its header (语音转文字 / title,
// ‹ back to the list), then the transcript (transcribe_view_detail.go).
func (a *app) transcriptPage(id string) {
	c := ui.Current()
	t := c.Theme()
	a.trNarrow = a.pageWidth() < px(t, 560)
	a.trTight = a.pageWidth() < px(t, 760)
	if a.trSel != id {
		a.selectTranscript(id)
	}
	pageHeaderBar(pageHead{title: a.transcriptTitleOf(id), parent: pageTitle("/transcripts"), up: "/transcripts"})
	scrollView(a, "tr-main").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
		ui.Column().Style(style.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t))).Children(func() {
			ui.Column().Style(style.Gap(px(t, sp3))).Children(func() { a.transcriptDetail() })
		})
	})
}

// transcriptTitleOf is transcript id's title, for its page's header.
func (a *app) transcriptTitleOf(id string) string {
	if a.trDetail != nil && a.trDetail.ID == id {
		return transcriptTitle(*a.trDetail)
	}
	for _, tr := range a.trList {
		if tr.ID == id {
			return transcriptTitle(tr)
		}
	}
	return i18n.T("Transcript")
}

// trModeControl is the quality: Fast (no word timings) or Accurate.
func (a *app) trModeControl(busy bool) {
	mode := segmentedStyle(usePtr(a, &a.trMode), i18n.T("Fast"), i18n.T("Accurate")).Key("tr-mode").Label(i18n.T("Transcription quality")).Disabled(busy).Style(style.NoShrink(true)).
		Tooltip(i18n.T("Fast gives the text without word timings. Accurate also times every word, for subtitles and editing."))
	mode.OnChange(func() {
		a.pullPtr(&a.trMode)
		m := settings.TranscribeAccurate
		if a.trMode == 0 {
			m = settings.TranscribeFast
		}
		a.updateSettings(func(s *settings.Settings) { s.Transcribe.Mode = m })
	})
}

// trSpeakersToggle is the Speakers option: transcribe with the speakers
// model (thread #48), which labels who says what. Disabled when the
// catalogue has none.
func (a *app) trSpeakersToggle(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	e, ok := catalog.Builtin().SpeakersModel()
	on := a.prefs.Transcribe.Speakers && ok
	label := i18n.X("transcribe option", "Speakers")
	tip := i18n.T("Tell who says what: transcribe with %s (slower than the default).", modelRef(e))
	var b ui.Element
	if a.trNarrow || a.trTight {
		b = iconToggle(icons.UsersGroupRounded, on, label)
	} else {
		b = ghostBase().Style(style.Padding(t.Space(1.5), t.Space(2)), style.Gap(t.Space(1.5)), style.NoShrink(true)).Label(label).Checked(on)
		if on {
			b.Style(style.Background(k.Pressed))
		}
		b.Children(func() {
			col := k.Text2
			if on {
				col = k.Text
			}
			ui.Icon(icons.UsersGroupRounded.Get(on)).Style(style.Width(labelIcon(t)), style.Height(labelIcon(t)), style.TextColor(col))
			ui.Text(label).Style(style.SingleLine(true), style.TextColor(col))
		})
	}
	b.Tooltip(tip).Disabled(busy || !ok).OnClick(func() {
		defer a.bump()
		a.toggleTranscribeSpeakers()
	})
}

// trOutputFormats are the preferred output formats offered in the
// Transcribe composer.
var trOutputFormats = []string{
	settings.TranscribeOutputTXT,
	settings.TranscribeOutputMD,
	settings.TranscribeOutputMDPlain,
	settings.TranscribeOutputSRT,
	settings.TranscribeOutputVTT,
	settings.TranscribeOutputASS,
}

func outputFormatLabel(f string) string {
	switch f {
	case settings.TranscribeOutputMD:
		return i18n.T("Markdown (timestamps)")
	case settings.TranscribeOutputMDPlain:
		return i18n.T("Markdown (plain)")
	case settings.TranscribeOutputSRT:
		return "SRT"
	case settings.TranscribeOutputVTT:
		return "VTT"
	case settings.TranscribeOutputASS:
		return "ASS"
	default:
		return "TXT"
	}
}

func outputFormatShortLabel(f string) string {
	switch f {
	case settings.TranscribeOutputMD:
		return i18n.T("Markdown (timestamps)")
	case settings.TranscribeOutputMDPlain:
		return i18n.T("Markdown (plain)")
	case settings.TranscribeOutputSRT:
		return "SRT"
	case settings.TranscribeOutputVTT:
		return "VTT"
	case settings.TranscribeOutputASS:
		return "ASS"
	default:
		return "TXT"
	}
}

// trModelButton picks the speech-to-text model ("Auto (recommended)" or
// any catalogue STT model). When Speakers is enabled, it shows that the
// speakers model (MOSS-Transcribe-Diarize) will be used.
func (a *app) trModelButton(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	if moss, ok := a.trSpeakersModel(); ok {
		label := moss.Label
		tip := i18n.T("Speakers is on: using %s", moss.Label)
		var btn ui.Element
		if a.trNarrow || a.trTight {
			btn = iconButton(icons.Box, label)
		} else {
			btn = dropButton(icons.Box, label).Style(style.MaxWidth(px(t, 190)))
		}
		btn.Key("tr-model-picker").Label(i18n.T("Speech-to-text model")).Tooltip(tip).Disabled(true)
		return
	}
	curID := a.trSelectedModelID()
	label := i18n.T("Auto (recommended)")
	if curID != "" {
		if e, ok := catalog.Builtin().ByID(curID); ok {
			label = e.Label
		}
	}
	var btn ui.Element
	if a.trNarrow || a.trTight {
		btn = iconButton(icons.Box, label)
	} else {
		btn = dropButton(icons.Box, label).Style(style.MaxWidth(px(t, 190)))
	}
	btn.Key("tr-model-picker").Label(i18n.T("Speech-to-text model")).Tooltip(i18n.T("Speech-to-text model")).Disabled(busy).Menu(func(m *ui.Menu) {
		m.Item(i18n.T("Auto (recommended)")).Checked(curID == "").OnClick(func() {
			defer a.bump()
			a.setTranscribeModel("")
		})
		m.Separator()
		for _, e := range sttEntries() {
			id := e.ID
			m.Item(e.Label).Checked(curID == id).OnClick(func() {
				defer a.bump()
				a.setTranscribeModel(id)
			})
		}
	})
}

// trOutputFormatButton picks the preferred output format for export and copy.
func (a *app) trOutputFormatButton(busy bool) {
	c := ui.Current()
	t := curTheme(c)
	cur := a.trOutputFormat()
	label := outputFormatShortLabel(cur)
	var btn ui.Element
	if a.trNarrow || a.trTight {
		btn = iconButton(icons.FileText, label)
	} else {
		btn = dropButton(icons.FileText, label).Style(style.MaxWidth(px(t, 175)))
	}
	btn.Key("tr-output-format").Label(i18n.T("Output format")).Tooltip(i18n.T("Preferred output format for export and copy")).Disabled(busy).Menu(func(m *ui.Menu) {
		for _, f := range trOutputFormats {
			format := f
			m.Item(outputFormatLabel(format)).Checked(cur == format).OnClick(func() {
				defer a.bump()
				a.updateSettings(func(s *settings.Settings) { s.Transcribe.OutputFormat = format })
			})
		}
	})
}

// trModelLine summarizes the active model, language and word-timestamp
// status for the current Transcribe configuration.
func (a *app) trModelLine() string {
	e := a.trModel(a.trMode == 0)
	wt := i18n.T("No word timestamps")
	if a.trHasWordTimes() {
		wt = i18n.T("With word timestamps")
	}
	return strings.Join([]string{e.Label, langName(a.prefs.Transcribe.Language), wt}, " · ")
}

// trExportOrder returns ExportFormats with the user's preferred output
// format placed first.
func (a *app) trExportOrder() []string {
	pref := a.trOutputFormat()
	out := make([]string, 0, len(services.ExportFormats))
	out = append(out, pref)
	for _, f := range services.ExportFormats {
		if f != pref {
			out = append(out, f)
		}
	}
	return out
}

// trLanguageButton picks the language spoken, or detection.
func (a *app) trLanguageButton(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	p := &a.trLang
	name := langName(a.prefs.Transcribe.Language)
	var btn ui.Element
	if a.trNarrow || a.trTight {
		btn = iconButton(icons.Global, name)
	} else {
		btn = dropButton(icons.Global, name).Style(style.MaxWidth(px(t, 180)))
	}
	btn.Tooltip(i18n.T("Language spoken"))
	btn.OnClick(func() {
		defer a.bump()
		p.open = !p.open
	})
	ui.Popover(btn, usePtr(a, &p.open), func(panel ui.Element) {
		panel.Style(popoverMotion())
		langs := lang.All()
		if q := strings.TrimSpace(p.query); q != "" {
			langs = lang.Search(q)
		}
		supported := a.trLanguages(a.trMode == 0)
		opts := lang.Annotate(langs, supported)
		if len(supported) == 0 {
			for i := range opts {
				opts[i].Supported = true
			}
		}
		opts = sortSupported(opts)
		choose := func(code string) {
			p.open = false
			a.updateSettings(func(s *settings.Settings) { s.Transcribe.Language = code })
		}
		ui.Column().Key("tr-lang-picker").Style(style.Width(px(t, 300)), style.Gap(px(t, sp1)), style.Padding(px(t, sp1))).Children(func() {
			uiTextInput(usePtr(a, &p.query)).Placeholder(i18n.T("Search 650 languages")).Key("tr-lang-search").Label(i18n.T("Search languages")).Style(searchInputRadius(t))
			auto := ui.ButtonBase().Key("tr-lang-auto").Style(style.Padding(px(t, 5), px(t, sp2)), style.Radius(px(t, radiusControl)), style.Gap(px(t, sp2)), style.Align(style.Center)).Label(i18n.T("Auto-detect"))
			auto.Style(style.Hover(style.Background(k.Hover)))
			auto.OnClick(func() {
				defer a.bump()
				choose("")
			})
			auto.Children(func() {
				ui.Text(i18n.T("Auto-detect")).Style(style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
				if a.prefs.Transcribe.Language == "" {
					iconMark(icons.Check, k.AccentInk, "")
				}
			})
			indices := make([]int, len(opts))
			for i := range indices {
				indices[i] = i
			}
			ui.List(indices, func(i int) string { return opts[i].Code }, func(i int, _ ui.ListRow) {
				o := opts[i]
				row := ui.ButtonBase().Key("tr-lang-"+o.Code).Style(style.Padding(px(t, 4), px(t, sp2)), style.Radius(px(t, radiusControl)), style.Gap(px(t, 6)), style.Align(style.Center)).Disabled(!o.Supported).Label(o.NameIn(i18n.Locale()))
				if o.Supported {
					code := o.Code
					row.Style(style.Hover(style.Background(k.Hover))).OnClick(func() {
						choose(code)
						a.bump()
					})
				}
				row.Children(func() {
					color := k.Text
					if !o.Supported {
						color = k.Text3
					}
					ui.Text(o.Flag()).Style(style.Width(px(t, 22)))
					ui.Text(o.NameIn(i18n.Locale())).Style(style.TextColor(color), style.Grow(1), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
					if o.Code == a.prefs.Transcribe.Language {
						iconMark(icons.Check, k.AccentInk, "")
					}
					ui.Text(o.Code).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
				})
			}).Key("tr-lang-list").Style(style.Height(func() float32 { return min(px(t, 280), c.Size().Get().Height*0.45) }))
		})
	})
}

// sortSupported puts the languages a model speaks first.
func sortSupported(opts []lang.Option) []lang.Option {
	out := make([]lang.Option, 0, len(opts))
	for _, o := range opts {
		if o.Supported {
			out = append(out, o)
		}
	}
	for _, o := range opts {
		if !o.Supported {
			out = append(out, o)
		}
	}
	return out
}
