package main

// The takes on the Assets page (assets*.go): the search (the library's
// full-text index), the filters (all / starred, by model), a take's
// details pane with its whole recipe and render, its waveform, and the
// cap (Settings → Studio: keep at most N takes), which prunes the oldest
// takes that are not starred.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/music"
	"github.com/hehehai/AudioSmith/internal/settings"
)

// historyView is the Assets page's view state (History before 0.5 F5).
type historyView struct {
	query     string
	filter    int    // takes: 0 all, 1 starred
	model     string // takes: a model's name, or "" (shown as All models)
	kind      int    // into assetKinds (assets.go)
	source    int    // into assetSources
	selected  string // the take in the details pane
	searchFor string // the query results are for
	results   map[string]bool
	keepTakes float64 // Settings → Studio

	exports             []core.Export // the export records (assets.go)
	exLoaded, exLoading bool
	dirty               bool            // the records changed: read again
	details             map[string]bool // renders' "How it was made" shown

	ask     asset // the asset Delete on its focused row asks about
	askOpen bool  // that question shows

	// Versioned asset caches (assets.go): O(1) invalidation with no per-frame hashing.
	takeRows     []asset
	takeLocale   string
	takeRev      uint64
	takeBuiltRev uint64
	otherRev     uint64

	// Cached sorted otherAssets and merged assets list (assets.go).
	otherKey   otherAssetsKey
	otherRows  []asset
	mergedTake uint64
	mergedKey  otherAssetsKey
	mergedRows []asset
}

// Music variants can share the same repository, including old HTTP takes.
func takeModelName(t *core.Take) string {
	if t.Origin == core.TakeMusic || t.Music != nil {
		if e, ok := musicTakeEntry(t); ok {
			return e.DisplayName()
		}
		if t.Music != nil && t.Music.ModelID != "" {
			return t.Music.ModelID
		}
	}
	return modelName(t.Model)
}

// historyModels are the models of the takes, for the filter.
func (a *app) historyModels() []string {
	seen := make(map[string]struct{}, 8)
	var out []string
	add := func(n string) {
		if n == "" {
			return
		}
		if _, ok := seen[n]; !ok {
			seen[n] = struct{}{}
			out = append(out, n)
		}
	}
	musicRepos := make(map[string]bool, len(a.takePages.musicModels))
	for _, mm := range a.takePages.musicModels {
		musicRepos[mm.Model] = true
		tk := core.Take{Model: mm.Model, Origin: core.TakeMusic, Music: &core.TakeMusicMeta{ModelID: mm.ModelID}}
		add(takeModelName(&tk))
	}
	for _, repo := range a.takePages.models {
		if !musicRepos[repo] {
			add(modelName(repo))
		}
	}
	for i := range a.takes {
		add(takeModelName(&a.takes[i]))
	}
	slices.Sort(out)
	return out
}

// openPath opens a folder or file with the system (Finder); tests
// replace it.
var openPath = func(path string) { mygo.Shell.OpenPath(path) }

// openTakesFolder shows the takes' folder in Finder (Assets' header).
func (a *app) openTakesFolder() { openPath(a.takeStore.AudioDir()) }

// recipeRows are a take's recipe as label/value pairs.
func recipeRows(t *core.Take) [][2]string {
	name := takeModelName(t)
	rows := [][2]string{{i18n.T("Model"), name}}
	tech := catalog.Builtin().TechnicalName(t.Model)
	if t.Origin == core.TakeMusic || t.Music != nil {
		if e, ok := musicTakeEntry(t); ok {
			tech = modelDetailLabel(e)
		}
	}
	add := func(label, value string) {
		if value != "" {
			rows = append(rows, [2]string{label, value})
		}
	}
	if tech != name {
		add(i18n.T("Technical name"), tech) // the family and version (thread #45)
	}
	add(i18n.T("Voice"), t.Voice)
	add(i18n.T("Credit"), t.Credit)
	add(i18n.T("Language"), t.Language)
	if t.RefAudio != "" {
		add(i18n.T("Reference clip"), t.RefAudio)
		add(i18n.T("Reference transcript"), t.RefText)
	}
	f := func(v float64, format string) string {
		if v == 0 {
			return ""
		}
		return fmt.Sprintf(format, v)
	}
	add(i18n.T("Speed"), f(t.Speed, "%.2f×"))
	add(i18n.T("Duration"), f(t.Duration, "%.1f s"))
	if t.Steps > 0 {
		add(i18n.T("Refinement steps"), fmt.Sprint(t.Steps))
	}
	add(i18n.T("Temperature"), f(t.Temperature, "%.2f"))
	add(i18n.T("Top P"), f(t.TopP, "%.2f"))
	if t.MaxTokens > 0 {
		add(i18n.T("Max tokens"), fmt.Sprint(t.MaxTokens))
	}
	add(i18n.T("Guidance"), f(t.Guidance, "%.1f"))
	if t.Seed != 0 || (t.Music != nil && t.Music.ModelID == music.FlashModelID) {
		seed := fmt.Sprint(t.Seed)
		if t.Render != nil && t.Render.SeedPinned {
			seed += " · " + i18n.T("pinned")
		}
		add(i18n.T("Seed"), seed)
	}
	if r := t.Render; r != nil {
		volume := i18n.T("As the model made it")
		if r.Master != "" && r.Master != "raw" {
			volume = i18n.T("Evened out (%s)", r.Master)
		}
		add(i18n.T("Volume"), volume)
		numbers := i18n.T("Read as words")
		if r.NoNormalize {
			numbers = i18n.T("Left as written")
		}
		add(i18n.T("Numbers"), numbers)
		if t.HasWords() {
			add(i18n.T("Timestamps"), i18n.N(len(r.Words), "%d word", "%d words", len(r.Words)))
		}
	}
	add(i18n.T("File"), fileDetails(t))
	add(i18n.T("Made"), i18n.DateTime(t.CreatedAt))
	add(i18n.T("Length"), renderedIn(t))
	return rows
}

// takeDetails is the History's details pane.
func (a *app) takeDetails(tk *core.Take) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	ui.Column().Key("details-"+tk.ID).Style(style.Padding(px(t, panelPad)), style.Gap(px(t, sp3))).Children(func() {
		panelHeader(i18n.T("Take details"), a.dismissPanel("details"))
		a.outputPanel(tk, false)
		ui.Row().Style(style.Gap(px(t, sp2))).Children(func() {
			tip := i18n.T("Load the whole recipe into the studio, seed included")
			if tk.Origin == core.TakeMusic || tk.Music != nil {
				tip = i18n.T("Reuse settings")
			}
			primaryButton(i18n.T("Reuse")).Tooltip(tip).OnClick(func() {
				defer a.bump()
				a.reuse(tk)
			})
		})
		sectionTitle(i18n.T("Script"))
		ui.Text(tk.Text).Selectable()
		sectionTitle(i18n.T("Recipe"))
		ui.Column().Style(style.Gap(px(t, sp1))).Children(func() {
			for _, row := range recipeRows(tk) {
				ui.Row().Key("recipe-" + row[0]).Style(style.Gap(px(t, sp2))).Children(func() {
					ui.Text(row[0]).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.Width(px(t, 116)), style.NoShrink(true))
					ui.Text(row[1]).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0)).Selectable()
				})
			}
		})
		if tk.Render != nil && len(tk.Render.Chunks) > 1 {
			sectionTitle(i18n.N(len(tk.Render.Chunks), "%d chunk", "%d chunks", len(tk.Render.Chunks)))
			ui.Column().Style(style.Gap(px(t, 2))).Children(func() {
				for i, ch := range tk.Render.Chunks {
					row := ui.ButtonBase().Key(fmt.Sprintf("chunk-%d", i)).Style(style.Padding(px(t, 3), px(t, 6)), style.Radius(px(t, radiusTag)), style.Gap(px(t, sp1)), style.Align(style.Center)).
						Label(ch.Text).Tooltip(i18n.T("Play from here"))
					row.Style(style.Hover(style.Background(k.Hover)))
					row.OnClick(func() {
						defer a.bump()
						a.seekTake(tk, ch.Start)
					})
					row.Children(func() {
						ui.Textf("%d", i+1).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.Width(px(t, 18)), style.NoShrink(true))
						ui.Text(tlClock(ch.Start)).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.AccentInk), style.Width(px(t, 48)), style.NoShrink(true))
						ui.Text(ch.Text).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
						if ch.Cached {
							ui.Text(i18n.T("cached")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
						}
					})
				}
			})
		}
	})
}

// historySettings is the History's part of Settings → Studio.
func (a *app) historySettings() {
	c := ui.Current()
	t := c.Theme()
	a.history.keepTakes = float64(a.prefs.Studio.KeepTakes)
	settingRow("keep-takes", i18n.T("Keep at most"), i18n.T("Takes in the history; beyond it the oldest ones that are not starred are deleted. 0 keeps every take."), func() {
		numberInput(usePtr(a, &a.history.keepTakes), 0, 100000, 10, numOpts{
			Label: i18n.T("Keep at most"),
			Width: px(t, 120),
			OnChange: func(v float64) {
				n := int(v)
				a.history.keepTakes = v
				a.updateSettings(func(s *settings.Settings) { s.Studio.KeepTakes = n })
			},
		}).Key("keep-takes")
	})
}

func (a *app) waveform(cl *core.Take) {
	c := ui.Current()
	t := curTheme(c)
	a.requestPeaks(cl)
	peaks, ready := a.peaks[cl.ID]
	w := ui.ButtonBase().Key("wave").Style(style.Grow(1), style.MinWidth(0), style.Height(px(t, 44))).Label(i18n.T("Waveform")).Tooltip(i18n.T("Click to seek"))
	w.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 {
			if a.pl.Current() != cl.ID || a.pl.Streaming(cl.ID) {
				a.pl.Stop()
				a.play(cl)
			}
			a.pl.Seek(cl.ID, ev.X/max(w.Bounds().W, 1))
			a.bump()
		}
	})
	played, muted := style.Palette.Accent, style.Palette.TextMuted.Alpha(0.45)
	pl := &a.pl
	id := cl.ID
	w.Draw(func(p *ui.Painter, r ui.Rect) {
		if !ready {
			// Placeholder: faint stubs where the bars will be.
			step := r.W / peakCount
			bar := max(step*0.6, 1)
			for i := range peakCount {
				p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + r.H/2 - 1, W: bar, H: 2}, muted.Alpha(0.5), bar/2)
			}
			return
		}
		n := len(peaks)
		if n == 0 {
			p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, muted)
			return
		}
		progress := pl.Progress(id)
		step := r.W / float32(n)
		bar := max(step*0.6, 1)
		for i, v := range peaks {
			h := max(v*r.H, 2)
			x := r.X + float32(i)*step
			color := muted
			if float32(i)/float32(n) < progress {
				color = played
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + (r.H-h)/2, W: bar, H: h}, color, bar/2)
		}
		if pl.Playing(id) {
			p.AnimationFrame()
		}
	})
}

func clipMeta(cl *core.Take) string {
	parts := []string{takeModelName(cl)}
	if cl.Voice != "" {
		parts = append(parts, cl.Voice)
	}
	if cl.Language != "" {
		parts = append(parts, cl.Language)
	}
	parts = append(parts, i18n.T("%.1f s", cl.AudioSeconds))
	if rtf := cl.RTF(); rtf > 0 {
		parts = append(parts, i18n.T("%.1f× realtime", rtf))
	}
	parts = append(parts, i18n.DateTime(cl.CreatedAt))
	return strings.Join(parts, " · ")
}
