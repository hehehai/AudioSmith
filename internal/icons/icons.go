// Package icons holds the Solar icons AudioSmith shows, each in its
// Linear variant (everywhere) and its Bold one (the sidebar's chosen
// page, active toggles). solar_gen.go is generated from the
// @iconify-json/solar package at a pinned version:
//
//	go generate ./internal/icons
//
// To use another icon, add its base name ("soundwave", without -linear
// or -bold) to names.txt and generate again. Solar is by 480 Design,
// under CC BY 4.0; the attribution is in NOTICE and Settings → About.
//
// Two icons are Hugeicons instead (hugeicons.go, kept by hand): Play and
// Pause, the glyphs of every audio playback button, from
// @iconify-json/hugeicons (MIT, by Hugeicons).
package icons

//go:generate go run github.com/hehehai/actnowkit/cmd/actnow-icons --app AudioSmith --names names.txt --out solar_gen.go --pkg icons

import "github.com/egoist/mygo/ui"

// Icon is an icon in its two variants.
type Icon struct {
	Name         string // Solar's base name, "soundwave"; "hugeicons:play" for a Hugeicon
	Linear, Bold *ui.SVG
}

// Get is the icon's Bold variant when bold is true, its Linear one
// otherwise.
func (i Icon) Get(bold bool) *ui.SVG {
	if bold {
		return i.Bold
	}
	return i.Linear
}

// solar parses an icon's two bodies (24×24 SVG content).
func solar(name, linear, bold string) Icon {
	return Icon{Name: name, Linear: parse(linear), Bold: parse(bold)}
}

func parse(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">` + body + `</svg>`))
}
