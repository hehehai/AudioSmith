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

//go:generate go run ./gen

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// Icon is an icon in its two variants.
type Icon struct {
	Name         string // Solar's base name, "soundwave"; "hugeicons:play" for a Hugeicon
	linear, bold *variant
}

// Get is the icon's Bold variant when bold is true, its Linear one
// otherwise.
func (i Icon) Get(bold bool) *ui.SVG {
	if bold {
		return i.Bold()
	}
	return i.Linear()
}

// Variants are shared across value copies of an Icon. Parse only when a
// view first requests that weight, not on every launch or MCP relay.
type variant struct {
	body string
	once sync.Once
	svg  *ui.SVG
}

func (v *variant) image() *ui.SVG {
	if v == nil {
		return nil
	}
	v.once.Do(func() { v.svg = parse(v.body) })
	return v.svg
}

func (i Icon) Linear() *ui.SVG { return i.linear.image() }
func (i Icon) Bold() *ui.SVG   { return i.bold.image() }

func solar(name, linear, bold string) Icon {
	return Icon{Name: name, linear: &variant{body: linear}, bold: &variant{body: bold}}
}

func parse(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">` + body + `</svg>`))
}
