package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func testOrbApp(motion bool) *app {
	a := &app{}
	a.testMotion = motion
	return a
}

func cloneRGBA(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func rgbaDiff(a, b *image.RGBA) int {
	if a.Bounds() != b.Bounds() || len(a.Pix) != len(b.Pix) {
		return -1
	}
	diff := 0
	for i := 0; i < len(a.Pix); i += 4 {
		dr := absInt(int(a.Pix[i]) - int(b.Pix[i]))
		dg := absInt(int(a.Pix[i+1]) - int(b.Pix[i+1]))
		db := absInt(int(a.Pix[i+2]) - int(b.Pix[i+2]))
		da := absInt(int(a.Pix[i+3]) - int(b.Pix[i+3]))
		if dr+dg+db+da > 6 {
			diff++
		}
	}
	return diff
}

func renderOrbPNG(a *app, opts voiceOrbOpts) *image.RGBA {
	d := int(opts.Size)
	if d <= 0 {
		d = int(listThumbD)
	}
	tt := ui.NewTester(func() {
		a.voiceOrb(opts)
	}, float32(d), float32(d))
	defer tt.Close()
	tt.Frame()
	return cloneRGBA(tt.Image())
}

func TestVoiceOrbShaderAndDeterminism(t *testing.T) {
	if voiceOrbShader == nil {
		t.Fatal("voiceOrbShader is nil")
	}

	// Same ID produces identical palette, seed, and pixels.
	p1, s1 := voiceOrbIdentity("arch-warm-narrator", "Warm Narrator")
	p2, s2 := voiceOrbIdentity("arch-warm-narrator", "Different Label")
	if p1 != p2 || s1 != s2 {
		t.Fatalf("same ID gave (%d,%v) vs (%d,%v)", p1, s1, p2, s2)
	}

	// Empty ID falls back to Name deterministically.
	pn1, sn1 := voiceOrbIdentity("", "Luna")
	pn2, sn2 := voiceOrbIdentity("", "Luna")
	if pn1 != pn2 || sn1 != sn2 {
		t.Fatalf("empty ID fallback not deterministic: (%d,%v) vs (%d,%v)", pn1, sn1, pn2, sn2)
	}

	// Different IDs spread across palettes and produce distinct pixels.
	a := testOrbApp(false)
	imgA1 := renderOrbPNG(a, voiceOrbOpts{ID: "voice-alpha-01", Name: "Alpha", Size: 64})
	imgA2 := renderOrbPNG(a, voiceOrbOpts{ID: "voice-alpha-01", Name: "Alpha", Size: 64})
	if d := rgbaDiff(imgA1, imgA2); d != 0 {
		t.Fatalf("same ID rendered %d differing pixels", d)
	}

	seenPalettes := map[int]bool{}
	distinctCenter := false
	cA := imgA1.RGBAAt(32, 32)
	for _, id := range []string{"v-solar", "v-coral", "v-ocean", "v-mint", "v-sunset", "v-lavender", "v-magma", "v-cobalt"} {
		pi, _ := voiceOrbIdentity(id, id)
		seenPalettes[pi] = true
		imgB := renderOrbPNG(a, voiceOrbOpts{ID: id, Name: id, Size: 64})
		cB := imgB.RGBAAt(32, 32)
		if absInt(int(cA.R)-int(cB.R))+absInt(int(cA.G)-int(cB.G))+absInt(int(cA.B)-int(cB.B)) > 30 {
			distinctCenter = true
		}
	}
	if len(seenPalettes) < 4 {
		t.Fatalf("expected palette diversity across voices, only saw %d palettes", len(seenPalettes))
	}
	if !distinctCenter {
		t.Fatal("expected distinct center pixel colors across different voice IDs")
	}
}

func TestVoiceOrbCircleMaskAndFluidGradient(t *testing.T) {
	a := testOrbApp(false)
	// Place orb on a vivid sentinel background to verify transparent corners
	// and opaque interior.
	bg := s.RGB(255, 0, 255)
	tt := ui.NewTester(func() {
		ui.Box().Style(s.Width(64), s.Height(64), s.Background(bg)).Children(func() {
			a.voiceOrb(voiceOrbOpts{ID: "arch-ocean-deep", Name: "Ocean", Size: 64})
		})
	}, 64, 64)
	defer tt.Close()
	tt.Frame()
	img := cloneRGBA(tt.Image())

	// Four corners must reveal the underlying sentinel background untouched.
	for _, pt := range [][2]int{{0, 0}, {63, 0}, {0, 63}, {63, 63}} {
		px := img.RGBAAt(pt[0], pt[1])
		if px.R != 255 || px.G != 0 || px.B != 255 {
			t.Fatalf("corner (%d,%d) = %v, want transparent over sentinel bg (255,0,255)", pt[0], pt[1], px)
		}
	}

	// Center must be fully opaque orb color (not sentinel magenta).
	center := img.RGBAAt(32, 32)
	if center.A != 255 || (center.R == 255 && center.G == 0 && center.B == 255) {
		t.Fatalf("center = %v, want opaque orb color", center)
	}

	// Interior must exhibit rich multi-color gradient (not a flat solid circle).
	minR, maxR := 255, 0
	minG, maxG := 255, 0
	minB, maxB := 255, 0
	for y := 12; y <= 52; y += 2 {
		for x := 12; x <= 52; x += 2 {
			dx, dy := x-32, y-32
			if dx*dx+dy*dy > 20*20 {
				continue
			}
			px := img.RGBAAt(x, y)
			if int(px.R) < minR {
				minR = int(px.R)
			}
			if int(px.R) > maxR {
				maxR = int(px.R)
			}
			if int(px.G) < minG {
				minG = int(px.G)
			}
			if int(px.G) > maxG {
				maxG = int(px.G)
			}
			if int(px.B) < minB {
				minB = int(px.B)
			}
			if int(px.B) > maxB {
				maxB = int(px.B)
			}
		}
	}
	span := (maxR - minR) + (maxG - minG) + (maxB - minB)
	if span < 90 {
		t.Fatalf("interior color span too flat (%d: R %d..%d G %d..%d B %d..%d)", span, minR, maxR, minG, maxG, minB, maxB)
	}
}

func TestVoiceOrbCustomPortraitPreserved(t *testing.T) {
	a := testOrbApp(false)
	// Solid pure green custom portrait.
	src := image.NewRGBA(image.Rect(0, 0, 16, 16))
	draw.Draw(src, src.Bounds(), &image.Uniform{color.RGBA{16, 230, 24, 255}}, image.Point{}, draw.Src)
	bmp := ui.NewBitmap(src)
	img := renderOrbPNG(a, voiceOrbOpts{ID: "custom-voice", Name: "Custom", Img: bmp, Size: 48})
	c := img.RGBAAt(24, 24)
	if c.G < 200 || c.R > 40 || c.B > 50 {
		t.Fatalf("custom portrait center = %v, expected green user bitmap preserved", c)
	}
}

func TestVoiceOrbSchemeAMotionRestPlayingHoverAmbient(t *testing.T) {
	// 1. Resting orb: zero animation frames, zero pixel drift, zero rebuilds.
	t.Run("rest-idle", func(t *testing.T) {
		a := testOrbApp(true)
		builds := 0
		tt := ui.NewTester(func() {
			builds++
			a.voiceOrb(voiceOrbOpts{ID: "rest-orb", Name: "Rest", Size: 48})
		}, 64, 64)
		defer tt.Close()
		tt.Frame()
		before := cloneRGBA(tt.Image())
		st0 := tt.Stats()

		tt.Advance(400 * time.Millisecond)
		after := cloneRGBA(tt.Image())
		st1 := tt.Stats()

		if d := rgbaDiff(before, after); d != 0 {
			t.Fatalf("resting orb changed %d pixels over 400ms", d)
		}
		if builds != 1 {
			t.Fatalf("resting orb builds = %d, want 1", builds)
		}
		if st1.Painted != st0.Painted {
			t.Fatalf("resting orb repainted unexpectedly: painted %d -> %d", st0.Painted, st1.Painted)
		}
		if st1.Restyled != st0.Restyled || st1.Made != st0.Made {
			t.Fatalf("resting orb mutated tree/styles: made %d->%d restyled %d->%d", st0.Made, st1.Made, st0.Restyled, st1.Restyled)
		}
	})

	// 2. Playing orb: animates smoothly with zero page rebuilds and zero style growth.
	t.Run("playing", func(t *testing.T) {
		a := testOrbApp(true)
		builds := 0
		tt := ui.NewTester(func() {
			builds++
			a.voiceOrb(voiceOrbOpts{ID: "play-orb", Name: "Play", Size: 48, Playing: true})
		}, 64, 64)
		defer tt.Close()
		tt.Frame()
		before := cloneRGBA(tt.Image())
		st0 := tt.Stats()

		tt.Advance(300 * time.Millisecond)
		after := cloneRGBA(tt.Image())
		st1 := tt.Stats()

		if d := rgbaDiff(before, after); d < 30 {
			t.Fatalf("playing orb barely moved: %d changed pixels", d)
		}
		if builds != 1 {
			t.Fatalf("playing orb triggered view rebuilds: builds=%d, want 1", builds)
		}
		if st1.Made != st0.Made || st1.Restyled != st0.Restyled || st1.Bindings != st0.Bindings {
			t.Fatalf("playing orb grew nodes/styles/bindings: made %d->%d restyled %d->%d bindings %d->%d",
				st0.Made, st1.Made, st0.Restyled, st1.Restyled, st0.Bindings, st1.Bindings)
		}
	})

	// 3. Card hover signal: starts moving on hover, decelerates cleanly to rest on leave.
	t.Run("card-hover", func(t *testing.T) {
		a := testOrbApp(true)
		builds := 0
		var cardHover *ui.Signal[bool]
		tt := ui.NewTester(func() {
			builds++
			cardHover = ui.NewSignal(false)
			card := ui.Row().Style(s.Width(100), s.Height(64), s.Align(s.Center))
			card.OnHover(func(in bool) { cardHover.Set(in) })
			card.Children(func() {
				a.voiceOrb(voiceOrbOpts{ID: "hover-orb", Name: "Hover", Size: 48, Hover: cardHover})
			})
		}, 120, 80)
		defer tt.Close()
		tt.Frame()
		img0 := cloneRGBA(tt.Image())
		tt.Advance(200 * time.Millisecond)
		if d := rgbaDiff(img0, tt.Image()); d != 0 {
			t.Fatalf("unhovered card orb moved %d pixels", d)
		}

		// Hover the card area (outside the orb itself) to verify external Hover signal works.
		stBefore := tt.Stats()
		tt.MoveTo(ui.Point{X: 80, Y: 32})
		tt.Advance(300 * time.Millisecond)
		imgHovered := cloneRGBA(tt.Image())
		stHovered := tt.Stats()

		if d := rgbaDiff(img0, imgHovered); d < 20 {
			t.Fatalf("hovered card orb did not animate: %d changed pixels", d)
		}
		if builds != 1 {
			t.Fatalf("hover animation rebuilt view: builds=%d, want 1", builds)
		}
		if stHovered.Made != stBefore.Made || stHovered.Restyled != stBefore.Restyled {
			t.Fatalf("hover animation grew nodes/styles: made %d->%d restyled %d->%d",
				stBefore.Made, stHovered.Made, stBefore.Restyled, stHovered.Restyled)
		}

		// Leave card and let velocity decay cleanly to rest.
		tt.MoveTo(ui.Point{X: 118, Y: 78})
		tt.Advance(900 * time.Millisecond)
		imgStopped := cloneRGBA(tt.Image())
		stStopped := tt.Stats()

		// Further advance must produce zero pixel change and zero repaints.
		tt.Advance(400 * time.Millisecond)
		if d := rgbaDiff(imgStopped, tt.Image()); d != 0 {
			t.Fatalf("orb kept moving after hover leave settled: %d changed pixels", d)
		}
		if tt.Stats().Painted != stStopped.Painted {
			t.Fatalf("orb kept repainting after settling: painted %d -> %d", stStopped.Painted, tt.Stats().Painted)
		}
	})

	// 4. Ambient hero orb: drifts gently, stops immediately on ReduceMotion or hidden window.
	t.Run("ambient-reduce-motion-and-hidden", func(t *testing.T) {
		a := testOrbApp(true)
		builds := 0
		tt := ui.NewTester(func() {
			builds++
			a.voiceOrb(voiceOrbOpts{ID: "hero-orb", Name: "Hero", Size: 64, Ambient: true})
		}, 80, 80)
		defer tt.Close()
		tt.Frame()
		img0 := cloneRGBA(tt.Image())

		tt.Advance(500 * time.Millisecond)
		img1 := cloneRGBA(tt.Image())
		if d := rgbaDiff(img0, img1); d < 15 {
			t.Fatalf("ambient hero orb did not drift: %d changed pixels", d)
		}
		if builds != 1 {
			t.Fatalf("ambient orb rebuilt view: builds=%d, want 1", builds)
		}

		// Hidden window must stop animation immediately with zero rebuilds.
		tt.SetWindowHidden(true)
		tt.Frame()
		stHid := tt.Stats()
		tt.Advance(500 * time.Millisecond)
		if builds != 1 {
			t.Fatalf("hidden ambient orb rebuilt view: builds=%d, want 1", builds)
		}
		if tt.Stats().Painted != stHid.Painted {
			t.Fatalf("hidden ambient orb kept repainting: painted %d -> %d", stHid.Painted, tt.Stats().Painted)
		}

		// Unhiding resumes gentle ambient drift.
		tt.SetWindowHidden(false)
		tt.Frame()
		imgResume0 := cloneRGBA(tt.Image())
		tt.Advance(500 * time.Millisecond)
		if d := rgbaDiff(imgResume0, tt.Image()); d < 10 {
			t.Fatalf("ambient orb did not resume after unhide: %d changed pixels", d)
		}

		// Enabling ReduceMotion stops motion immediately.
		a.prefs.Appearance.ReduceMotion = true
		tt.Frame()
		imgRM := cloneRGBA(tt.Image())
		stRM := tt.Stats()
		tt.Advance(500 * time.Millisecond)
		if d := rgbaDiff(imgRM, tt.Image()); d != 0 {
			t.Fatalf("ReduceMotion orb still moved: %d changed pixels", d)
		}
		if tt.Stats().Painted != stRM.Painted {
			t.Fatalf("ReduceMotion orb kept repainting: painted %d -> %d", stRM.Painted, tt.Stats().Painted)
		}
	})
}

func TestVoiceOrbPreviewSheet(t *testing.T) {
	outPath := os.Getenv("VOICE_ORB_PREVIEW_OUT")
	if outPath == "" {
		return
	}
	a := testOrbApp(false)
	// Pick 6 IDs that land on 6 distinct curated palettes.
	chosen := make([]string, 0, 6)
	seen := map[int]bool{}
	for _, cand := range []string{
		"solar-narrator", "coral-host", "ocean-guide", "mint-tutor",
		"sunset-story", "terracotta-warm", "lavender-calm", "glacier-news",
		"magma-trailer", "forest-doc", "rose-podcast", "cobalt-studio",
	} {
		pi, _ := voiceOrbIdentity(cand, cand)
		if !seen[pi] {
			seen[pi] = true
			chosen = append(chosen, cand)
			if len(chosen) == 6 {
				break
			}
		}
	}

	const orbD = 64
	const pad = 16
	w := pad + len(chosen)*(orbD+pad)
	rowH := orbD + pad*2
	h := rowH * 2
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(float32(w)), s.Height(float32(h))).Children(func() {
			for _, bg := range []s.Color{s.RGB(248, 248, 250), s.RGB(24, 24, 28)} {
				ui.Row().Style(s.Width(float32(w)), s.Height(float32(rowH)), s.Background(bg), s.Padding(pad), s.Gap(pad), s.Align(s.Center)).Children(func() {
					for _, id := range chosen {
						a.voiceOrb(voiceOrbOpts{ID: id, Name: id, Size: orbD})
					}
				})
			}
		})
	}, float32(w), float32(h))
	defer tt.Close()
	tt.Frame()
	sheet := cloneRGBA(tt.Image())

	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create preview: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, sheet); err != nil {
		t.Fatalf("encode preview: %v", err)
	}
}
