package main

// Original miniature record sleeves. Two inks on coloured stock; a shared
// 64-unit grid keeps the silhouettes legible on the little starter buttons.
import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func musicCover(key string, size float32) {
	sleeve := musicSleeves[key]
	if sleeve == nil {
		sleeve = musicSleeves["personal"]
	}
	d := px(curTheme(ui.Current()), size)
	ui.Image(sleeve).Style(style.Width(d), style.Height(d), style.Radius(d/7), style.NoShrink(true))
}

func sleeve(paper, ink, accent, art string) *ui.SVG {
	data := `<svg xmlns="http://www.w3.org/2000/svg" width="64" height="64" viewBox="0 0 64 64"><rect width="64" height="64" fill="#` + paper + `"/>` + art + `</svg>`
	return ui.MustParseSVG([]byte(strings.NewReplacer("@", "#"+ink, "~", "#"+accent).Replace(data)))
}

var musicSleeves = map[string]*ui.SVG{
	// A guitar soundhole, rosette and strings.
	"lofi": sleeve("d8b493", "453832", "ffe8c2", `
 <g transform="rotate(24 32 32)"><circle cx="32" cy="40" r="22" fill="none" stroke="@" stroke-width="2"/>
 <circle cx="32" cy="40" r="18" fill="@"/><path fill="@" d="M21 -16h22v30H21z"/>
 <path stroke="~" d="M24 -16V80M27 -16V80M30 -16V80M33 -16V80M36 -16V80M39 -16V80"/></g>`),
	// Flowers in the afternoon sun.
	"pop": sleeve("c98f82", "533c39", "ffedd0", `
 <path fill="none" stroke="@" stroke-width="2" d="M38 70Q20 39 38 22M33 60Q43 44 61 37"/>
 <path fill="@" d="M32 56Q8 53 8 31Q27 36 32 56M36 56Q38 37 63 35Q54 56 36 56"/>
 <path fill="~" d="M29 17C17 0 46 -5 40 15C56 0 64 30 43 24C61 37 34 48 35 28C26 49 9 28 26 23C3 23 17 2 29 17"/><circle cx="34" cy="21" r="6" fill="@"/>`),
	"cinematic": sleeve("afc6cb", "263c49", "fff2d7", `
 <circle cx="40" cy="24" r="15" fill="~"/><path fill="@" d="M0 44L16 18L26 31L31 27L48 48L64 36V64H0Z"/>
 <path fill="~" d="M8 32L16 18L25 30L17 26L16 32L14 27Z"/><path fill="none" stroke="~" d="M0 47Q17 40 34 49T68 44M0 51Q17 44 34 53T68 48M0 55Q17 48 34 57T68 52"/>`),
	"synthwave": sleeve("343349", "da9084", "f8d5b2", `
 <circle fill="@" cx="32" cy="27" r="19"/><path stroke="#343349" stroke-width="2" d="M8 24H56M8 29H56M8 34H56"/>
 <path fill="#343349" d="M0 36H64V64H0Z"/><path fill="none" stroke="~" d="M0 36H64M0 41H64M0 49H64M0 60H64M0 48L23 36M0 64L27 36M21 64L30 36M43 64L34 36M64 64L37 36M64 48L41 36"/>`),
	"jazz": sleeve("29434a", "abc0b1", "f5ce88", `
 <circle fill="~" cx="45" cy="17" r="10"/><path fill="@" d="M0 64V30H9V15L22 11V41H32V25H41V47H53V34H64V64Z"/>
 <path stroke="~" stroke-width="3" d="M13 21h5m-5 7h5m-5 7h5m18 0h2m19 8h4"/>
 <path d="M0 56Q23 43 30 54T67 47V64H0Z" fill="#29434a"/>`),
	"piano": sleeve("e6e1cf", "393e40", "a3b9bc", `
 <circle cx="47" cy="29" r="24" fill="~"/><g transform="rotate(-25 32 32)">
 <path stroke="@" d="M-15 38H78M2 38V4M12 38V4M22 38V4M32 38V4M42 38V4M52 38V4M62 38V4"/>
 <path stroke="@" stroke-width="6" d="M2 38V17M12 38V17M22 38V17M42 38V17M52 38V17M72 38V17"/></g>`),
	"house": sleeve("c6bead", "485052", "fcf2d7", `
 <path fill="@" d="M0 0H28V12H38V24H48V36H58V48H64V64H0Z"/>
 <path fill="none" stroke="~" stroke-width="2" d="M0 42H12V30H22V18H32M0 52H22V40H32V28H42M0 62H32V50H42V38H52"/>
 <circle fill="~" cx="51" cy="12" r="8"/>`),
	"folk": sleeve("b5c1a2", "3a4e43", "f9eac5", `
 <circle fill="~" cx="19" cy="18" r="9"/><path fill="@" d="M0 28Q30 46 64 20V64H0Z"/>
 <path fill="~" d="M26 64Q-3 51 35 45T28 34Q64 38 37 46T54 64Z"/>
 <path fill="@" d="M38 10L45 33H31ZM52 5L59 28H45Z"/>`),
	"personal": sleeve("bcb9b2", "414044", "f6f1dd", `
 <circle cx="32" cy="32" r="27" fill="@"/><circle cx="32" cy="32" r="11" fill="~"/><circle cx="32" cy="32" r="3" fill="@"/>
 <path stroke="~" fill="none" d="M10 32Q10 10 32 10M15 32Q15 15 32 15M54 32Q54 54 32 54M49 32Q49 49 32 49"/>`),
}
