package main

// Localised arrangements shared by the starter buttons and the style library.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/settings"
)

type musicExample struct {
	key          string
	label        string
	scene, genre string
	instrumental bool
	duration     float64
	bpm          string
	prompt       map[string]string
	lyrics       map[string]string
}

func musicExamples() []musicExample {
	return []musicExample{
		{
			key:   "lofi",
			label: i18n.T("Lo-fi guitar BGM"),
			scene: i18n.T("Study"), genre: i18n.T("Lo-fi"),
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
			key:   "pop",
			label: i18n.T("Acoustic pop vocal"),
			scene: i18n.T("Evening"), genre: i18n.T("Pop"),
			instrumental: false,
			duration:     30,
			bpm:          "78",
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
			key:   "cinematic",
			label: i18n.T("Cinematic orchestral"),
			scene: i18n.T("Film"), genre: i18n.T("Orchestral"),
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
			key:   "synthwave",
			label: i18n.T("Upbeat synthwave"),
			scene: i18n.T("Road trip"), genre: i18n.T("Electronic"),
			instrumental: false,
			duration:     30,
			bpm:          "118",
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
		{
			key: "jazz", label: i18n.T("Midnight jazz trio"), scene: i18n.T("Evening"), genre: i18n.T("Jazz"), instrumental: true, duration: 45, bpm: "86",
			prompt: map[string]string{
				"en": "Intimate late-night jazz trio, brushed swing drums, upright bass answering a muted piano melody, dry small-room sound",
				"zh": "深夜小酒馆的爵士三重奏，鼓刷轻摇，低音提琴回应柔和的钢琴旋律，近距离录音，少混响",
				"ja": "深夜の小さなバーで奏でるジャズトリオ。ブラシのスウィング、柔らかなピアノに応えるウッドベース、残響は控えめ",
				"es": "Trío de jazz nocturno, batería con escobillas y swing, contrabajo en diálogo con un piano suave, acústica íntima y seca",
			},
		},
		{
			key: "piano", label: i18n.T("Felt piano in rain"), scene: i18n.T("Study"), genre: i18n.T("Ambient"), instrumental: true, duration: 60, bpm: "66",
			prompt: map[string]string{
				"en": "Ambient felt piano, a repeating four-note motif over distant rain and a slowly shifting cello drone, no percussion",
				"zh": "氛围音乐，毛毡钢琴反复弹奏四音动机，远处的雨声，缓慢变化的大提琴长音，无打击乐",
				"ja": "雨音とゆっくり移ろうチェロの持続音に、フェルトピアノが4音のモチーフを繰り返すアンビエント。打楽器なし",
				"es": "Piano de fieltro ambiental, motivo de cuatro notas sobre lluvia distante y un bordón de chelo que cambia lentamente, sin percusión",
			},
		},
		{
			key: "house", label: i18n.T("Daybreak house"), scene: i18n.T("Road trip"), genre: i18n.T("Electronic"), instrumental: true, duration: 30, bpm: "124",
			prompt: map[string]string{
				"en": "Melodic house, four-on-the-floor kick, syncopated plucked synth, airy pads opening into a bright octave bass groove",
				"zh": "旋律浩室，四拍底鼓，切分节奏的拨弦合成器，空灵铺底渐渐展开，明亮跳跃的八度贝斯",
				"ja": "メロディックハウス、四つ打ちのキック、シンコペーションの効いたプラック、空気感のあるパッドから弾むオクターブベースへ",
				"es": "House melódico, bombo a negras, sintetizador pulsado a contratiempo y colchones etéreos que dan paso a un bajo en octavas",
			},
		},
		{
			key: "folk", label: i18n.T("River folk"), scene: i18n.T("Film"), genre: i18n.T("Folk"), duration: 45, bpm: "96",
			prompt: map[string]string{
				"en": "Indie folk duet, dry close vocals, fingerpicked steel-string guitar, a mandolin countermelody and low harmonies in the chorus",
				"zh": "独立民谣二重唱，近距离干声，钢弦吉他指弹，曼陀林副旋律，副歌加入低声部和声",
				"ja": "インディーフォークのデュエット。近くで響くドライな歌声、指弾きのスチール弦ギター、マンドリンの対旋律、サビに低いハーモニー",
				"es": "Dúo de folk indie, voces cercanas y secas, guitarra de acero arpegiada, contracanto de mandolina y armonías graves en el estribillo",
			},
			lyrics: map[string]string{
				"en": "[Verse]\nWe drew a map in a line of sand\nThe river took it out of my hand\n\n[Chorus]\nRow me home by the sycamore tree\nLeave the light on the water for me",
				"zh": "[Verse]\n沙滩上画了一张地图\n河水悄悄把小路抹去\n\n[Chorus]\n划到老树下就到了家\n为我留一盏水上的灯吧",
				"ja": "[Verse]\n砂に描いた帰り道\n川がさらって消えていく\n\n[Chorus]\nあの木の下まで舟をこいで\n水面に灯りを残してね",
				"es": "[Verse]\nDibujamos un mapa en la arena\nSe lo llevó la marea llena\n\n[Chorus]\nRema hasta el árbol del viejo canal\nDeja una luz sobre el agua al pasar",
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

func (ex musicExample) recipe(lang string) settings.MusicRecipe {
	return settings.MusicRecipe{ID: ex.key, Name: ex.label, Prompt: ex.prompt[lang], Instrumental: ex.instrumental, Duration: ex.duration, BPM: ex.bpm}
}

func (a *app) musicExampleChips() {
	t := curTheme(ui.Current())
	k := tok(t)
	ui.Column().Key("music-examples").Style(style.Gap(px(t, sp2)), style.NoShrink(true)).Children(func() {
		caption(i18n.T("Get started with"))
		ui.Row().Style(style.Gap(px(t, sp2))).Children(func() {
			for _, ex := range musicExamples()[:2] {
				b := ghostBase().Key("music-ex-"+ex.key).Style(style.Gap(px(t, 6)), style.Align(style.Center), style.Padding(px(t, 4), px(t, 8), px(t, 4), px(t, 4)), style.BorderColor(k.Line), style.MinWidth(0)).Label(ex.label).Tooltip(i18n.T("Fill prompt and lyrics with an example")).Disabled(a.musicRunning)
				b.Children(func() { musicCover(ex.key, 24); truncText(ex.label).Style(style.FontSize(px(t, fsCaption))) })
				b.OnClick(func() { lang := a.musicExampleLang(); a.applyMusicStyle(ex.recipe(lang), ex.lyrics[lang]) })
			}
		})
	})
}

// insertMusicSectionTag appends a [Verse]/[Chorus]/[Bridge] tag to the lyrics buffer.
func (a *app) insertMusicSectionTag(tag string) {
	cur := strings.TrimRight(a.musicLyrics, " \t")
	switch {
	case strings.TrimSpace(cur) == "":
		a.musicLyrics = tag + "\n"
	case strings.HasSuffix(cur, "\n\n"):
		a.musicLyrics = cur + tag + "\n"
	case strings.HasSuffix(cur, "\n"):
		a.musicLyrics = cur + "\n" + tag + "\n"
	default:
		a.musicLyrics = cur + "\n\n" + tag + "\n"
	}
}
