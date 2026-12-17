package main

// Settings → Models & network's list (the Models page it was): the catalogue by kind, each entry's card with
// what of it is on disk, its details and actions, and the delete alert.
// The state, the downloads and the licence dialog are shell_models.go.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/licence"
	"github.com/hehehai/actnowkit/models"
)

// modelLangTier scores how well e fits the active UI language langCode
// (lower sorts earlier, preserving catalog order within each tier):
//
//	0: dedicated to langCode (e.g. Irodori-TTS for ja, English-only for en)
//	   or recommended first for langCode
//	1: supports langCode
//	2: language-agnostic (no language list)
//	3: other languages only
func modelLangTier(e catalog.Entry, langCode string) int {
	if len(e.Languages) == 0 {
		return 2
	}
	p, _ := catalog.PresetFor(e.ID)
	supports := false
	visibleCount := 0
	for _, l := range e.Languages {
		base := catalog.BaseLanguage(l.Code)
		if slices.Contains(p.HideLanguages, base) {
			continue
		}
		visibleCount++
		if base == langCode {
			supports = true
		}
	}
	if !supports {
		return 3
	}
	if visibleCount == 1 {
		return 0
	}
	if rec := catalog.Builtin().Recommended(catalog.WorkflowStudio, langCode); len(rec) > 0 && rec[0].ID == e.ID {
		return 0
	}
	return 1
}

// orderModelsForLocale returns entries stably sorted so models best suited
// to the active UI locale appear first within each model kind.
func orderModelsForLocale(entries []catalog.Entry, locale string) []catalog.Entry {
	langCode := catalog.BaseLanguage(locale)
	if langCode == "" {
		langCode = "en"
	}
	out := slices.Clone(entries)
	slices.SortStableFunc(out, func(a, b catalog.Entry) int {
		ka, kb := modelKindOf(a), modelKindOf(b)
		if ka != kb {
			return ka - kb
		}
		return modelLangTier(a, langCode) - modelLangTier(b, langCode)
	})
	return out
}

// modelsList is the head of Settings → Models & network (the Models
// page it was): the catalogue by kind, searchable, each entry's card.
func (a *app) modelsList() {
	c := ui.Current()
	t := c.Theme()
	entries := orderModelsForLocale(catalog.Builtin().Entries, i18n.Locale())
	counts := make([]int, len(modelKinds))
	for _, e := range entries {
		counts[0]++
		counts[modelKindOf(e)]++
	}
	labels := make([]string, len(modelKinds))
	for i, k := range modelKinds {
		labels[i] = k() + "  " + itoa(counts[i])
	}
	findSig := usePtr(a, &a.modelsFind)
	ui.Row().Key("models-toolbar").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		cur := ui.NewSignal(labels[a.modelsKind])
		uiSelect(cur, labels).Key("models-kind-select").Label(i18n.T("Kind of model")).Style(style.Width(px(t, 168)), style.NoShrink(true)).OnChange(func() {
			a.modelsKind = max(slices.Index(labels, cur.Peek()), 0)
			a.bump()
		})
		searchField("models-search", findSig, i18n.T("Search models by name, language or use"), 0).Label(i18n.T("Search models"))
		iconButton(icons.Refresh, i18n.T("Look again at what is on disk")).OnClick(func() {
			defer a.bump()
			a.refreshModels()
		})
		moreMenu("", func(m *ui.Menu) {
			m.Item(i18n.T("Open model folder")).OnClick(func() {
				defer a.bump()
				mygo.Shell.OpenPath(a.hubClient().Options().CacheDir)
			})
			m.Item(i18n.T("Download source and proxy")).OnClick(func() {
				defer a.bump()
				a.settingsReveal = "network" // under the list
			})
		})
	})
	ui.Column().Key("models-list-" + itoa(a.modelsKind)).Style(style.Gap(px(t, sp2))).Children(func() {
		ui.Dynamic(func() {
			find := strings.TrimSpace(findSig.Get())
			a.modelsFind = findSig.Peek()
			if find == "" {
				a.moveModelsBanner() // family_shared_view.go: the family's model folder
			}
			if find == "" && a.removedShows(a.modelsKind) {
				a.removedRow() // removed models still on disk
			}
			if (a.modelsKind == 0 || a.modelsKind == 1) && (find == "" || charactersEntry().Matches(find)) {
				a.charactersSettings() // voicevox_view.go: VOICEVOX / AivisSpeech
			}
			n := 0
			if (a.modelsKind == 0 || a.modelsKind == modelKindMusic) && (find == "" || aceMusicEntry().Matches(find)) {
				a.aceMusicSettings() // music_settings.go: ACE-Music-V1-Flash local HTTP connector
				n++
			}
			for _, e := range entries {
				if (a.modelsKind == 0 || modelKindOf(e) == a.modelsKind) && e.Matches(find) {
					a.modelCard(e)
					n++
				}
			}
			if n == 0 && find != "" {
				caption(i18n.T("No model matches")).Style(style.TextColor(tok(t).Text3), style.Padding(px(t, sp3), 0))
			}
		})
	})
}

// modelKindMusic is the index of Music in modelKinds.
const modelKindMusic = 4

// modelKinds are the Models page's tabs: all, then speech synthesis,
// speech recognition (with word alignment), language models, music
// generation and the rest (separation, speakers, VAD, enhancement, watermark).
var modelKinds = []func() string{
	func() string { return i18n.T("All") },
	func() string { return i18n.X("model kind", "Speech") },
	func() string { return i18n.X("model kind", "Transcription") },
	func() string { return i18n.X("model kind", "Writing") },
	func() string { return i18n.X("model kind", "Music") },
	func() string { return i18n.T("Other") },
}

// modelKindOf is the tab (an index of modelKinds) a catalogue entry is in.
func modelKindOf(e catalog.Entry) int {
	switch {
	case slices.Contains(e.Tasks, catalog.TaskTTS):
		return 1
	case slices.Contains(e.Tasks, catalog.TaskSTT), slices.Contains(e.Tasks, catalog.TaskAlign):
		return 2
	case slices.Contains(e.Tasks, catalog.TaskLLM):
		return 3
	case slices.Contains(e.Tasks, catalog.TaskMusic):
		return modelKindMusic
	}
	return 5
}

func (a *app) modelCard(e catalog.Entry) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	m := a.model(e)
	eng := a.engineSummary()
	loaded := false
	for _, r := range eng.Loaded {
		loaded = loaded || r == e.Repo
	}
	card().Style(style.Padding(px(t, sp3), px(t, sp4)), style.Gap(px(t, sp2))).Children(func() {
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			// Top row: name, tags and the top-right Details toggle.
			ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Start)).Children(func() {
				ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
					ui.Text(e.DisplayName()).Style(style.FontWeight(600), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(e.TechnicalSummary())
					if short := e.ShortLabel(); short != "" && !strings.EqualFold(short, e.DisplayName()) {
						ui.Text(short).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text3), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.Shrink(1)).Tooltip(e.TechnicalSummary())
					}
					modelTags(e, 0)
					if e.Hidden {
						tagChip(i18n.T("Preview"))
					}
					if e.NeedsReference {
						tagChip(i18n.T("Needs a reference clip"))
					}
					if loaded {
						ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
							statusDot(style.Palette.Success)
							ui.Text(i18n.T("In memory")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2))
						})
					}
				})
				a.modelDetailsToggle(e)
			})
			about := e.Description()
			ui.Text(about).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.MaxLines(2), style.Ellipsis("…")).Tooltip(about)
			var facts []string
			if n := len(e.Languages); n > 0 {
				facts = append(facts, i18n.N(n, "%d language", "%d languages", n))
			}
			if n := len(e.VoiceIDs()); n > 0 {
				facts = append(facts, i18n.N(n, "%d voice", "%d voices", n))
			}
			if s := catalog.HumanSize(e.Size); s != "" && !a.flashUnavailable(e) {
				facts = append(facts, i18n.T("%s download", s))
			}
			if e.MinMemoryGB > 0 {
				facts = append(facts, i18n.T("needs %g GB of memory", e.MinMemoryGB))
			}
			truncText(strings.Join(facts, " · ")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
			if a.flashUnavailable(e) {
				caption(flashUnavailableHint()).Style(style.TextColor(style.Palette.Warning))
			}
			if line := a.familyLine(e, m); line != "" {
				truncText(line).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2)) // family_reuse.go
			}
		})
		// Bottom row: download state, ActNow shared badge, licence and actions.
		ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(px(t, sp2)), style.Align(style.Center), style.Wrap(true)).Children(func() {
				ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					st := m.local.State
					switch {
					case m.downloading:
					case st == hub.Downloaded:
						ui.Icon(icons.CheckCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Success))
					case st == hub.Partial:
						ui.Icon(icons.DangerTriangle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Warning))
					}
					// Live (live.go): a download's percent follows its progress.
					ui.Text(func() string { a.liveTick(); return a.modelStateText(e, m) }).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.SingleLine(true))
				})
				if a.isSharedAcrossActNow(e, m) {
					tagChip(i18n.X("model badge", "ActNow shared")).Tooltip(i18n.T("Shared across ActNow"))
				}
				a.modelLicenceMeta(e)
			})
			ui.Row().Style(style.NoShrink(true), style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
				a.modelActions(e, m, loaded)
			})
		})
		if m.downloading {
			// The bar and the bytes are live (live.go).
			ui.ProgressBar(func() float64 {
				a.liveTick()
				if m.progress.TotalBytes > 0 {
					return float64(m.progress.Bytes) / float64(m.progress.TotalBytes)
				}
				return -1
			}).Label(i18n.T("Downloading %s", modelRef(e)))
			info := func() string {
				a.liveTick()
				info := i18n.T("%s of %s", mb(m.progress.Bytes), mb(m.progress.TotalBytes))
				if m.progress.Mirror != "" {
					info += " · " + strings.TrimPrefix(m.progress.Mirror, "https://")
				}
				return info
			}
			ui.Text(info).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2)).Tooltip(info)
		}
		if m.err != "" && !m.downloading {
			ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Start)).Children(func() {
				ui.Icon(icons.DangerCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Danger), style.NoShrink(true))
				ui.Text(m.err).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Danger), style.Grow(1), style.MinWidth(0)).Selectable()
				a.reportLink(failure{key: e.ID, title: i18n.T("The download failed"), code: codeModel, kind: kindModelDownload,
					where: "Models › Model card", message: m.err})
			})
		}
		if a.modelsDetail[e.ID] {
			a.modelDetails(e)
		}
	})
}

// modelDetailsToggle is the top-right Details button that folds or
// expands a.modelDetails(e) at the bottom of the card.
func (a *app) modelDetailsToggle(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	if a.modelsDetail == nil {
		a.modelsDetail = map[string]bool{}
	}
	open := a.modelsDetail[e.ID]
	label := i18n.T("Details")
	b := ui.ButtonBase().Key("details").Style(
		style.NoShrink(true),
		style.Gap(px(t, 2)),
		style.Align(style.Center),
		style.Padding(px(t, 1), px(t, 4)),
		style.Radius(px(t, radiusTag)),
		style.Hover(style.Background(k.Hover)),
	).Label(label).Checked(open)
	b.Children(func() {
		ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		ic := icons.AltArrowRight
		if open {
			ic = icons.AltArrowDown
		}
		ui.Icon(ic.Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text2))
	})
	b.OnClick(func() {
		defer a.bump()
		a.modelsDetail[e.ID] = !open
	})
}

// modelLicenceMeta renders the commercial-use indicator (and acceptance
// status / Review licence button) inline alongside the download state.
func (a *app) modelLicenceMeta(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		lic := e.Licence
		use := i18n.T("commercial use allowed")
		color := style.Palette.Success
		if e.Family == "acemusic" {
			use, color = i18n.T("Community licence"), k.Text2
		} else if !lic.Commercial {
			use, color = i18n.T("non-commercial use only"), style.Palette.Warning
		}
		statusDot(color)
		ui.Text(use).Style(style.FontSize(px(t, fsCaption)))
		if lic.RequiresAcceptance {
			if licence.Covers(a.accepted, e) {
				ui.Text("· "+i18n.T("accepted")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
			} else {
				ghostButton(i18n.T("Review licence")).Style(style.FontSize(px(t, fsCaption))).OnClick(func() {
					a.askLicence(e, nil)
					a.bump()
				})
			}
		}
	})
}

// modelDetails is the technical identity of a model, under its card's
// Details: what the app, the API and Hugging Face call it.
func (a *app) modelDetails(e catalog.Entry) {
	c := ui.Current()
	t := curTheme(c)
	lic := e.Licence.Name
	if !e.Licence.Commercial {
		lic += " · " + i18n.T("non-commercial use only")
	}
	rows := [][2]string{
		{i18n.T("Technical name"), modelDetailLabel(e)},
		{i18n.T("Family"), e.Family},
		{i18n.T("Model ID"), e.ID},
	}
	if e.Quantization != "" {
		rows = append(rows, [2]string{i18n.T("Quantisation"), e.Quantization})
	}
	rows = append(rows, [2]string{i18n.T("Download size"), catalog.HumanSize(e.Size)}, [2]string{i18n.T("Repository"), e.Repo})
	if e.Revision != "" {
		rows = append(rows, [2]string{i18n.T("Revision"), e.Revision[:min(len(e.Revision), 12)]})
	}
	rows = append(rows, [2]string{i18n.T("Licence"), lic})
	if e.Summary != "" && e.About != "" {
		rows = append(rows, [2]string{i18n.X("model detail", "About"), i18n.T(e.About)})
	}
	fillCard().Style(style.Padding(px(t, sp3)), style.Gap(px(t, sp2))).Children(func() {
		infoGrid(rows)
		if e.Licence.URL != "" {
			ui.Link(i18n.T("Model card"), e.Licence.URL).Style(style.FontSize(px(t, fsCaption)))
		}
	})
}

// modelActions are the buttons of an entry for its state: Download (or
// Resume), Cancel while it downloads, and the ⋯ menu (Verify, Show in
// Finder, Delete) once there are files.
func (a *app) modelActions(e catalog.Entry, m *modelState, loaded bool) {
	st := m.local.State
	switch {
	case m.downloading:
		iconButton(icons.CloseCircle, i18n.T("Cancel")).Tooltip(i18n.T("Cancel the download")).OnClick(func() {
			defer a.bump()
			a.cancelDownload(e)
		})
	case a.flashUnavailable(e): // No download, resume or use. Keep the file menu below.
	case st == hub.Partial:
		secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Resume")).Label(i18n.T("Resume")).OnClick(func() {
			defer a.bump()
			a.download(e)
		})
	case st != hub.Downloaded:
		secondaryIconButton(icons.DownloadMinimalistic, i18n.T("Download")).Label(i18n.T("Download")).Disabled(!m.known).OnClick(func() {
			defer a.bump()
			a.download(e)
		})
	case a.installedBy(e, m) != "":
		// Another app installed it: AudioSmith claims it to use it.
		uiButton(i18n.T("Use")).Key("use").Tooltip(i18n.T("Use it in AudioSmith too: nothing to download")).OnClick(func() {
			defer a.bump()
			a.useModel(e)
		})
	}
	if (st == hub.Downloaded || st == hub.Partial) && !m.downloading {
		snapshot := m.local.Snapshot
		moreMenu(i18n.T("More actions for %s", modelRef(e)), func(mm *ui.Menu) {
			if st == hub.Downloaded {
				mm.Item(i18n.T("Verify")).Disabled(m.verifying).OnClick(func() {
					defer a.bump()
					a.verifyModel(e)
				})
				mm.Item(i18n.T("Show in Finder")).OnClick(func() {
					defer a.bump()
					mygo.Shell.ShowItemInFolder(snapshot)
				})
				mm.Separator()
			}
			label := i18n.T("Delete")
			if loaded {
				label = i18n.T("Delete (unload it first)")
			}
			mm.Item(label).Disabled(loaded).OnClick(func() {
				defer a.bump()
				a.askDelete(e)
			})
		})
	}
}

// modelStateText says what of an entry is on disk.
func (a *app) modelStateText(e catalog.Entry, m *modelState) string {
	switch {
	case m.downloading && m.progress.Waiting:
		return waitingText(m.progress) // models_family.go
	case m.downloading:
		if m.progress.TotalBytes > 0 {
			return i18n.T("Downloading · %d%%", int(100*m.progress.Bytes/m.progress.TotalBytes))
		}
		return i18n.T("Starting the download…")
	case m.verifying:
		return i18n.T("Checking…")
	case !m.known:
		return i18n.T("Checking…")
	case m.local.State == hub.Downloaded:
		if m.local.Bytes == 0 && a.installedBy(e, m) != "" {
			return i18n.T("Downloaded")
		}
		return i18n.T("Downloaded · %s", mb(m.local.Bytes))
	case m.local.State == hub.Partial:
		return i18n.T("Incomplete · %s on disk", mb(m.local.Bytes))
	}
	if name := a.famDeleted[strings.ToLower(e.Repo)]; name != "" && !a.flashUnavailable(e) {
		return i18n.T("Deleted in %s · Download again", name) // family_app.go
	}
	return i18n.T("Not downloaded")
}

// mb formats bytes as the Models page shows them.
func mb(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.2f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.0f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

// modelsAlerts asks before deleting a model. A model another installed
// ActNow app uses gets the family's dialog (models_family.go); the files
// of one only a dev build uses stay too, but the dialog is the plain one.
func (a *app) modelsAlerts() {
	sharedOpen := ui.NewSignal(a.deleteAsk && len(a.deleteShared) > 0)
	plainOpen := ui.NewSignal(a.deleteAsk && len(a.deleteShared) == 0)
	ui.Watch(func() bool {
		_ = a.rev.Get()
		return a.deleteAsk && len(a.deleteShared) > 0
	}, func(want, _ bool) {
		if sharedOpen.Peek() != want {
			sharedOpen.Set(want)
		}
	})
	ui.Watch(func() bool {
		_ = a.rev.Get()
		return a.deleteAsk && len(a.deleteShared) == 0
	}, func(want, _ bool) {
		if plainOpen.Peek() != want {
			plainOpen.Set(want)
		}
	})
	firstPlain := true
	ui.Watch(plainOpen.Get, func(v, _ bool) {
		if firstPlain {
			firstPlain = false
			return
		}
		if !v && a.deleteAsk && len(a.deleteShared) == 0 {
			a.deleteAsk = false
			a.bumpLater()
		}
	})
	a.removeSharedDialog(sharedOpen) // models_family.go
	modalAlertDialogDynamic(plainOpen, func() (string, string, []ui.AlertButton) {
		e := a.deleting
		return i18n.T("Delete %s?", modelRef(e)), i18n.T("Its files leave the model folder. You can download it again."), []ui.AlertButton{
			{Label: i18n.T("Cancel")},
			{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
				a.deleteAsk = false
				a.deleteModel(e, models.ThisApp)
				a.bump()
			}},
		}
	})
}
