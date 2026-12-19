package main

// The Stories and Audiobook pages' production overrides and the book card
// (details, cover, loudness); split from longform_view.go.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfProduction are the production settings (under Advanced).
func (a *app) lfProduction(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	pr := &p.doc.Production
	e := entryFor(p.doc.Model)
	pre, _ := catalog.PresetFor(e.ID)
	rec := pre.ParamsFor(lfWorkflow(p))
	if modelInfo(e.Repo).Steps {
		cur := float64(pr.Steps)
		if cur == 0 {
			cur = services.StepsBalanced
			if rec.Steps != nil {
				cur = float64(*rec.Steps)
			}
		}
		tiers := tierSteps(rec)
		tier := slices.Index(tiers, cur)
		fieldInfo(i18n.T("Voice refinement"), i18n.T("More steps sound cleaner and take longer."), func() {
			tierSig := ui.NewSignal(tier)
			segmentedFit(tierSig, i18n.T("Fast"), i18n.T("Balanced"), i18n.T("Quality")).Label(i18n.T("Voice refinement")).Disabled(locked).OnChange(func() {
				if v := tierSig.Peek(); v >= 0 {
					pr.Steps = int(tiers[v])
					a.bump()
				}
			})
		})
	}
	if e.Has(catalog.CapGuidance) {
		g := shown(pr.Guidance, rec.Guidance, 2)
		gSig := localPtr(&g)
		ui.Column().Style(s.Gap(px(t, 4))).Children(func() {
			ui.Text(func() string { return i18n.T("Guidance %.1f", gSig.Get()) }).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
			snapped(ui.Slider(gSig, 0, 4).Key("lf-cfg").Label(i18n.T("Guidance")).Disabled(locked), &g, 0.1).OnChange(func() {
				pr.Guidance = gSig.Peek()
			})
		})
	}
	formRow("lf-vary-row", i18n.T("Vary repeated lines"), i18n.T("Give identical lines takes of their own instead of reusing one recording."), func() {
		ui.Switch(usePtr(a, &pr.VaryRepeats), "").Key("lf-vary").Label(i18n.T("Vary repeated lines")).Disabled(locked)
	})
	if _, paced := services.GapsOf(pr.Pacing); paced && p.kind == core.ProjectStory {
		caption(i18n.T("Gaps between lines follow the pacing: %s (Performance).", pacingLabel(pr.Pacing)))
	} else {
		lg := float64(pr.LineGapMs)
		lgSig := localPtr(&lg)
		ui.Column().Style(s.Gap(px(t, 4))).Children(func() {
			ui.Text(func() string { return i18n.T("Gap between lines %d ms", int(lgSig.Get())) }).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
			snapped(ui.Slider(lgSig, 0, 2000).Key("lf-line-gap").Label(i18n.T("Gap between lines")).Disabled(locked), &lg, 50).OnChange(func() {
				pr.LineGapMs = int(lgSig.Peek())
			})
		})
	}
	pg := float64(pr.ParagraphGapMs)
	pgSig := localPtr(&pg)
	ui.Column().Style(s.Gap(px(t, 4))).Children(func() {
		ui.Text(func() string { return i18n.T("Gap between paragraphs %d ms", int(pgSig.Get())) }).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
		snapped(ui.Slider(pgSig, 0, 3000).Key("lf-para-gap").Label(i18n.T("Gap between paragraphs")).Disabled(locked), &pg, 50).OnChange(func() {
			pr.ParagraphGapMs = int(pgSig.Peek())
		})
	})
	trim := !pr.KeepEdges
	trimSig := localPtr(&trim)
	formRow("lf-trim-row", i18n.T("Trim engine silence"), i18n.T("Cut the silence engines pad onto each chunk before joining, so the gaps above are what you hear."), func() {
		ui.Switch(trimSig, "").Key("lf-trim").Label(i18n.T("Trim engine silence")).Disabled(locked).OnChange(func() {
			defer a.bump()
			pr.KeepEdges = !trimSig.Peek()
		})
	})
	seed := float64(pr.Seed)
	formRow("lf-seed-row", i18n.T("Seed"), i18n.T("0: the project's own seed (%d), so a render can be made again from the cache.", p.doc.Seed), func() {
		numberInput(ui.NewSignal(seed), 0, 1<<31-1, 1, numOpts{Label: i18n.T("Seed"), Width: px(t, 160), Disabled: locked, OnChange: func(v float64) {
			pr.Seed = int64(v)
			a.bump()
		}})
	})
}

// Loudness choices of the book card.
var lfLoudness = []string{services.LoudnessOff, services.LoudnessACX, services.LoudnessPodcast}

// lfBookCard is the book's details, cover and loudness.
func (a *app) lfBookCard(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	b := &p.doc.Book
	for _, f := range []struct {
		key, label string
		v          *string
	}{
		{"author", i18n.T("Author"), &b.Author}, {"narrator", i18n.T("Narrator"), &b.Narrator},
		{"year", i18n.T("Year"), &b.Year}, {"genre", i18n.T("Genre"), &b.Genre},
	} {
		ui.Field(f.label, func() {
			uiTextInput(usePtr(a, f.v)).Key("book-" + f.key).Label(f.label).Disabled(locked)
		})
	}
	ui.Field(i18n.T("Description"), func() {
		uiTextArea(usePtr(a, &b.Description)).Lines(2, 6).Key("book-desc").Label(i18n.T("Description")).Style(s.MinHeight(0)).Disabled(locked)
	})
	ui.Row().Key("book-cover").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		if bmp := a.coverBitmap(b.Cover); bmp != nil {
			ui.Image(bmp).Style(s.Width(px(t, 36)), s.Height(px(t, 48)), s.Radius(px(t, 4)))
		}
		name := i18n.T("No cover")
		if b.Cover != "" {
			name = filepath.Base(b.Cover)
		}
		truncText(name).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2), s.Grow(1))
		ghostButton(i18n.T("Choose cover")).Tooltip(i18n.T("PNG or JPEG, at most 8 MB; embedded in M4B books")).Disabled(locked).OnClick(func() {
			defer a.bump()
			a.chooseCover(p)
		})
		if b.Cover != "" {
			iconButton(icons.TrashBinMinimalistic, i18n.T("Remove")).Disabled(locked).OnClick(func() {
				b.Cover = ""
				a.bump()
			})
		}
	})
	li := max(slices.Index(lfLoudness, b.Loudness), 0)
	note := i18n.T("Chapters as rendered, not normalised.")
	switch b.Loudness {
	case services.LoudnessACX:
		note = i18n.T("Audible's ACX: −19 LUFS, peaks under −3 dBTP; each chapter is checked.")
	case services.LoudnessPodcast:
		note = i18n.T("Podcast: −16 LUFS, peaks under −1.5 dBTP.")
	}
	fieldInfo(i18n.T("Loudness"), note, func() {
		segmentedFit(localPtr(&li), i18n.T("Off"), i18n.T("ACX"), i18n.T("Podcast")).Label(i18n.T("Loudness")).Disabled(locked).OnChange(func() {
			a.pullPtr(&li)
			defer a.bump()
			b.Loudness = lfLoudness[li]
		})
	})
}

// coverCache holds bounded LRU decoded cover thumbnails by path (main thread only).
var (
	coverCache   = newLRUCache[string, *ui.Bitmap](coverCacheMax)
	coverPending = map[string]bool{}
)

// decodeCoverBitmap decodes image bytes scaled down to thumbnail dimensions
// (at most coverMaxSide pixels on either side) so multi-megapixel covers
// never remain in RAM as oversized RGBA bitmaps.
func decodeCoverBitmap(data []byte) *ui.Bitmap {
	bmp, err := ui.DecodeBitmapScaled(data, coverMaxSide)
	if err != nil {
		return nil
	}
	return bmp
}

// coverBitmap is a cover's thumbnail, decoded in the background.
func (a *app) coverBitmap(path string) *ui.Bitmap {
	if path == "" {
		return nil
	}
	if bmp, ok := coverCache.get(path); ok {
		return bmp
	}
	if coverPending[path] {
		return nil
	}
	coverPending[path] = true
	a.background(func() {
		data, err := os.ReadFile(path)
		var bmp *ui.Bitmap
		if err == nil {
			bmp = decodeCoverBitmap(data)
		}
		a.post(func() {
			delete(coverPending, path)
			coverCache.put(path, bmp)
		})
	})
	return nil
}

// chooseCover asks for a cover image and copies it into the library.
func (a *app) chooseCover(p *lfPage) {
	a.openFile(mygo.OpenDialogOptions{Title: i18n.T("Choose cover"),
		Filters: fileTypes(i18n.T("Images"), "png", "jpg", "jpeg")}, func(path string) { a.setCover(p, path) })
}

// setCover copies an image into <data>/covers and makes it the cover.
func (a *app) setCover(p *lfPage, src string) {
	dir := filepath.Join(a.lib.store.Dir(), "covers")
	a.background(func() {
		fi, err := os.Stat(src)
		switch {
		case err != nil:
		case fi.Size() > services.MaxCoverBytes:
			err = fmt.Errorf("%s", i18n.T("%s is larger than 8 MB.", filepath.Base(src)))
		default:
			ext := strings.ToLower(filepath.Ext(src))
			if ext != ".png" && ext != ".jpg" && ext != ".jpeg" {
				err = fmt.Errorf("%s", i18n.T("A cover is a PNG or JPEG image."))
				break
			}
			dst := filepath.Join(dir, core.NewID(time.Now())+ext)
			if err = os.MkdirAll(dir, 0o755); err == nil {
				err = services.CopyFile(context.Background(), src, dst)
			}
			if err == nil {
				a.post(func() { p.doc.Book.Cover = dst })
				return
			}
		}
		a.post(func() { a.toastWarn(i18n.T("Can't use this cover: %v", err)) })
	})
}
