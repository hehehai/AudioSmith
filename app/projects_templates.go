package main

// The sample cards (0.5 F5; Projects' top row and Home's Samples tab). A
// card opens its sample (samples.go, samples_copy.go): a copy made into
// the library, or, until the sample is bundled, the built-in fallback.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// templateCards are the samples as cards in cols columns of one width.
func (a *app) templateCards(cols int) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	compact := a.toolCompact() // a short or narrow window: the titles only
	cardGrid("pj-templates", cols, func() {
		for _, s := range a.sampleCards() {
			b := ui.ButtonBase().Key("sample-"+s.key).Style(style.Direction(style.Vertical), style.Gap(px(t, sp2)), style.Padding(px(t, sp3)), style.Radius(px(t, radiusCard)), style.Background(k.Subtle), style.Align(style.Stretch), style.Justify(style.Start), style.MinWidth(0)).Label(s.title)
			b.Style(style.Hover(style.Background(k.Hover)))
			b.Children(func() {
				ui.Row().Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
					col := k.Text2
					if s.bundled != nil && strings.HasPrefix(s.bundled.Cover.Color, "#") {
						col = style.Hex(s.bundled.Cover.Color)
					}
					ui.Icon(s.icon.Linear).Style(style.Width(px(t, 18)), style.Height(px(t, 18)), style.TextColor(col))
					ui.Spacer()
					if s.soon {
						ui.Text(i18n.T("Coming soon")).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3), style.Padding(px(t, 1), px(t, 6)), style.Radius(px(t, radiusTag)), style.BorderWidth(1), style.BorderColor(k.Line), style.SingleLine(true))
					}
				})
				ui.Text(s.title).Style(style.FontWeight(600), style.MaxLines(2), style.Ellipsis("…"))
				if !compact {
					ui.Text(s.about).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2), style.MaxLines(2), style.Ellipsis("…"))
				}
			})
			b.OnClick(func() {
				defer a.bump()
				a.openSample(s.key)
			})
		}
	})
}

// sampleIcon is a sample card's cover icon by its manifest's name.
func sampleIcon(name string) (icons.Icon, bool) {
	switch name {
	case sampleStory:
		return storiesIcon, true
	case sampleAudiobook:
		return audiobookIcon, true
	case sampleNarration:
		return studioIcon, true
	case sampleDub:
		return dubIcon, true
	case sampleTranscriptKind:
		return transcribeIcon, true
	}
	return icons.Icon{}, false
}

// cardMin is a card's narrowest width in a card grid, DIPs at 100 %.
const cardMin = 160

// cardCols is how many cards of at least cardMin fit avail (a page's
// content width): 1 to 5. Projects' samples and project cards use the
// same count, so their columns line up.
func cardCols(t *ui.Theme, avail float32) int {
	gap := px(t, sp3)
	return max(1, min(5, int((avail+gap)/(px(t, cardMin)+gap))))
}

// cardGrid lays cards out in cols columns of one width: a short last row
// keeps the others' width (user, 11-02: cards must all be as wide).
func cardGrid(key string, cols int, body func()) {
	c := ui.Current()
	t := c.Theme()
	ui.Box().Key(key).Style(style.Columns(style.Repeat(max(1, cols), style.Fr(1))), style.GapX(px(t, sp3)), style.GapY(px(t, sp3))).Children(body)
}
