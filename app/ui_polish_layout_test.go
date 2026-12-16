package main

import (
	"math"
	"testing"

	"github.com/hehehai/AudioSmith/internal/gallery"
)

// TestVoiceDetailFavoriteAlignedWithClose verifies that the favorite star
// button sits in the top-right action row of detailHead, horizontally aligned
// with the Close button on the same row and to its left.
func TestVoiceDetailFavoriteAlignedWithClose(t *testing.T) {
	a, _, tt := newTestApp(t)
	tt.Resize(1200, 800)
	a.navigate("/voices/discover")
	archs := gallery.Default().All()
	if len(archs) == 0 {
		t.Fatal("expected at least one Discover voice")
	}
	a.gallery.detail = archs[0].ID
	a.bump()
	tt.Frame()
	tt.Frame()

	favRect, ok := tt.Find("Add to favorites")
	if !ok {
		t.Fatalf("favorite button not found in voice detail: %q", tt.Texts())
	}
	closeRect, ok := tt.Find("Close")
	if !ok {
		t.Fatalf("Close button not found in voice detail: %q", tt.Texts())
	}
	favCY := favRect.Y + favRect.H/2
	closeCY := closeRect.Y + closeRect.H/2
	if math.Abs(float64(favCY-closeCY)) > 4 {
		t.Fatalf("favorite button not on same row as Close: fav=%+v (cy=%.1f), close=%+v (cy=%.1f)",
			favRect, favCY, closeRect, closeCY)
	}
	if favRect.X >= closeRect.X {
		t.Fatalf("favorite button should sit left of Close: fav.X=%.1f, close.X=%.1f", favRect.X, closeRect.X)
	}
}

// TestDesignAndCloneStepperInHeader verifies that on desktop widths both
// Design and Quick clone render their stepper inline inside the page header
// row (sharing the header title's Y band), and on narrow widths the stepper
// drops cleanly to its own row below the header.
func TestDesignAndCloneStepperInHeader(t *testing.T) {
	a, _, tt := newTestApp(t)

	check := func(path, stepLabel string) {
		t.Helper()
		tt.Resize(1200, 800)
		a.navigate(path)
		a.bump()
		tt.Frame()
		tt.Frame()

		crumbRect, ok := tt.Find("Back to New voice")
		if !ok {
			t.Fatalf("%s: header breadcrumb not found: %q", path, tt.Texts())
		}
		stepRect, ok := tt.Find(stepLabel)
		if !ok {
			t.Fatalf("%s: step %q not found: %q", path, stepLabel, tt.Texts())
		}
		crumbCY := crumbRect.Y + crumbRect.H/2
		stepCY := stepRect.Y + stepRect.H/2
		if math.Abs(float64(crumbCY-stepCY)) > 8 {
			t.Fatalf("%s (wide): stepper not in header row: crumb=%+v (cy=%.1f), step=%+v (cy=%.1f)",
				path, crumbRect, crumbCY, stepRect, stepCY)
		}
		if stepRect.X <= crumbRect.X+crumbRect.W {
			t.Fatalf("%s (wide): stepper overlaps header left: crumb=%+v, step=%+v", path, crumbRect, stepRect)
		}

		// Narrow window: stepper drops below header bar.
		tt.Resize(560, 800)
		a.bump()
		tt.Frame()
		tt.Frame()

		narrowCrumb, ok := tt.Find("Back to New voice")
		if !ok {
			t.Fatalf("%s (narrow): header breadcrumb not found", path)
		}
		narrowStep, ok := tt.Find(stepLabel)
		if !ok {
			t.Fatalf("%s (narrow): step %q not found", path, stepLabel)
		}
		if narrowStep.Y < narrowCrumb.Y+narrowCrumb.H {
			t.Fatalf("%s (narrow): stepper should drop below header row: crumb=%+v, step=%+v",
				path, narrowCrumb, narrowStep)
		}
	}

	check("/voices/new/design", "Describe")
	check("/voices/new/clone", "Add a recording")
}
