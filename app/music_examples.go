package main

// Music's empty-state quick example chips: 4 localized presets across en, zh,
// ja, and es that populate prompt, lyrics, mode, and suggested duration in one
// click.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

type musicExample struct {
	key          string
	label        string
	icon         icons.Icon
	instrumental bool
	duration     float64
	bpm          string
	language     map[string]string
	prompt       map[string]string
	lyrics       map[string]string
}

func musicExamples() []musicExample {
	return []musicExample{
		{
			key:          "lofi",
			label:        i18n.T("Lo-fi guitar BGM"),
			icon:         icons.HeadphonesRound,
			instrumental: true,
			duration:     30,
			bpm:          "82",
			prompt: map[string]string{
				"en": "Warm lo-fi acoustic guitar instrumental, soft Rhodes chords, vinyl crackle, relaxed study beat",
				"zh": "温暖的 Lo-Fi 原声吉他纯音乐，柔和电钢琴和弦，轻微黑胶底噪，放松舒缓的节拍",
				"ja": "温かみのあるローファイ・アコースティックギターのインストゥルメンタル、柔らかなエレピ、心地よいチルビート",
				"es": "Guitarra acústica lo-fi cálida instrumental, acordes suaves de piano eléctrico, ritmo relajado para estudiar",
			},
		},
		{
			key:          "pop",
			label:        i18n.T("Acoustic pop vocal"),
			icon:         icons.Microphone3,
			instrumental: false,
			duration:     30,
			bpm:          "78",
			language: map[string]string{
				"en": "en",
				"zh": "zh",
				"ja": "ja",
				"es": "es",
			},
			prompt: map[string]string{
				"en": "Gentle acoustic pop ballad, clear upfront female vocal, clean fingerpicked guitar and soft piano, light reverb",
				"zh": "清澈靠前的普通话女声独唱，极简干净的指弹木吉他与轻柔钢琴伴奏，极少混响，无厚重合成器铺底",
				"ja": "優しいアコースティック・ポップ・バラード、クリアで温かみのある女性ボーカル、ピアノとフィンガーピッキングギター、控えめなリバーブ",
				"es": "Balada pop acústica suave, voz femenina clara y cercana, piano delicado y guitarra acústica limpia, reverberación sutil",
			},
			lyrics: map[string]string{
				"en": "[Verse]\nStreetlights flicker in the evening rain\nQuiet footsteps down the windowpane\n[Chorus]\nStay with me until the morning light\nHold this melody through the night",
				"zh": "[Verse]\n晚风吹过街角的灯火\n细雨落在安静的窗前\n[Chorus]\n陪我看完这一场星光\n把温柔的旋律留在身旁",
				"ja": "[Verse]\n夕暮れの街に灯る光\n静かな風が窓を揺らす\n[Chorus]\n朝が来るまでそばにいて\nこのメロディを忘れないで",
				"es": "[Verse]\nLas luces brillan tras la lluvia gris\nPasos suaves cerca del jardín\n[Chorus]\nQuédate conmigo hasta el amanecer\nQue esta melodía vuelva a renacer",
			},
		},
		{
			key:          "cinematic",
			label:        i18n.T("Cinematic orchestral"),
			icon:         icons.Stars,
			instrumental: true,
			duration:     45,
			bpm:          "92",
			prompt: map[string]string{
				"en": "Sweeping cinematic orchestral score, soaring strings, warm French horns, subtle timpani swell, hopeful mood",
				"zh": "史诗感电影配乐，宏大悠扬的弦乐群，温暖的圆号与定音鼓渐强，充满希望的氛围",
				"ja": "壮大な映画音楽オーケストラ、伸びやかなストリングス、温かなホルンとティンパニのクレッシェンド",
				"es": "Banda sonora orquestal cinematográfica, cuerdas emotivas, trompas cálidas y crescendo esperanzador",
			},
		},
		{
			key:          "synthwave",
			label:        i18n.T("Upbeat synthwave"),
			icon:         icons.Soundwave,
			instrumental: false,
			duration:     30,
			bpm:          "118",
			language: map[string]string{
				"en": "en",
				"zh": "zh",
				"ja": "ja",
				"es": "es",
			},
			prompt: map[string]string{
				"en": "Upbeat retro 80s synthwave, shimmering arpeggios, punchy analog bass, clear bright vocals, neon night drive",
				"zh": "轻快复古 80 年代流行合成器，清晰靠前的普通话人声，干脆的模拟贝斯与简洁鼓点，少量混响",
				"ja": "アップビートな80年代レトロ・シンセウェーブ、きらめくアルペジオ、アナログベースとクリアで明るいボーカル",
				"es": "Synthwave retro animado de los 80, arpegios brillantes, bajo analógico potente y voz clara y luminosa",
			},
			lyrics: map[string]string{
				"en": "[Verse]\nNeon highways glowing in the dark\nChasing echoes of a midnight spark\n[Chorus]\nTurn it up and ride into the sky\nFeel the rhythm as the city flies",
				"zh": "[Verse]\n霓虹公路在夜色里闪耀\n追逐午夜划过的星火\n[Chorus]\n加速驶向无尽的夜空\n感受城市律动在心中",
				"ja": "[Verse]\nネオンのハイウェイが夜に光る\n真夜中の火花を追いかけて\n[Chorus]\nボリューム上げて空へ駆け出そう\n街のリズムを感じながら",
				"es": "[Verse]\nAutopistas de neón en la ciudad\nSiguiendo luces en la oscuridad\n[Chorus]\nSube el ritmo y vuela sin parar\nBajo el cielo eléctrico al pasar",
			},
		},
	}
}

func (a *app) musicExampleLang() string {
	if a.musicLang != "" {
		l := catalog.BaseLanguage(a.musicLang)
		if l == "en" || l == "zh" || l == "ja" || l == "es" {
			return l
		}
	}
	l := catalog.BaseLanguage(i18n.Locale())
	if l == "zh" || l == "ja" || l == "es" {
		return l
	}
	return "en"
}

func (a *app) fillMusicExample(ex musicExample) {
	lang := a.musicExampleLang()
	p := ex.prompt[lang]
	if p == "" {
		p = ex.prompt["en"]
	}
	a.musicPrompt = p
	if ex.instrumental {
		a.musicMode = musicModeInstrumental
		a.musicLyrics = ""
		a.musicLang = ""
	} else {
		a.musicMode = musicModeVocal
		ly := ex.lyrics[lang]
		if ly == "" {
			ly = ex.lyrics["en"]
		}
		a.musicLyrics = ly
		if l := ex.language[lang]; l != "" {
			a.musicLang = l
		} else if l := ex.language["en"]; l != "" {
			a.musicLang = l
		}
	}
	if ex.duration > 0 {
		a.musicDuration = ex.duration
	}
	a.musicBPM = ex.bpm
}

func (a *app) musicExampleChips() {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ui.Column().Key("music-examples").Style(style.Gap(px(t, sp2)), style.NoShrink(true)).Children(func() {
		ui.Text(i18n.T("Get started with")).Style(style.FontSize(px(t, fsCaption)), style.TextColor(k.Text2))
		ui.Row().Style(style.Wrap(true), style.GapX(px(t, sp2)), style.GapY(px(t, sp2))).Children(func() {
			for _, ex := range musicExamples() {
				ex := ex
				b := ui.ButtonBase().Key("music-ex-"+ex.key).Style(
					style.Gap(px(t, 6)),
					style.Align(style.Center),
					style.Padding(px(t, 5), px(t, 10)),
					style.Radius(px(t, radiusControl)),
					style.BorderWidth(1),
					style.BorderColor(k.Line),
					style.Hover(style.Background(k.Hover)),
					style.Pressed(style.Background(k.Pressed)),
				).Label(ex.label).Tooltip(i18n.T("Fill prompt and lyrics with an example"))
				b.Children(func() {
					ui.Icon(ex.icon.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(k.Text2), style.NoShrink(true))
					ui.Text(ex.label).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true))
				})
				b.OnClick(func() {
					defer a.bump()
					a.fillMusicExample(ex)
				})
			}
		})
	})
}
