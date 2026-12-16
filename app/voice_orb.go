package main

// ElevenLabs-style GPU fluid sphere icons ("Voice Orbs") for voice avatars.
//
// Each voice gets a deterministic 4-color palette and unique initial phase
// derived via FNV-1a from its stable key (ID, falling back to Name). When a
// custom portrait bitmap is present, the user's photo is preserved as-is.
//
// Motion follows Tiered Scheme A for zero idle overhead:
//   - At rest (list/card/picker, not hovered, not playing): static frame,
//     no frame loop, zero CPU/GPU work.
//   - Hover (self or parent card/row Hover signal): smooth fluid flow,
//     decelerating cleanly to rest on pointer leave.
//   - Playing (preview active): livelier continuous flow.
//   - Ambient (detail/editor/clone hero orb): gentle slow continuous drift.
//   - ReduceMotion or hidden window: immediately stops with zero rebuilds.

import (
	"hash/fnv"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

// voiceOrbShader renders an antialiased 3D domain-warped fluid sphere with
// soft off-center lighting, fresnel rim glow, and size-adaptive micro-grain.
// Output is premultiplied RGBA per MyGo's ui/shader contract.
var voiceOrbShader = shader.MustCompile(`package main

var Time float
var Seed float
var Energy float
var C0 vec3
var C1 vec3
var C2 vec3
var C3 vec3

func rot2(a float) mat2 {
	c := cos(a)
	sn := sin(a)
	return mat2(c, -sn, sn, c)
}

func hash21(p vec2) float {
	p3 := fract(vec3(p.x, p.y, p.x) * 0.1031)
	d := dot(p3, vec3(p3.y, p3.z, p3.x)+33.33)
	p3 = p3 + vec3(d, d, d)
	return fract((p3.x + p3.y) * p3.z)
}

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	minD := min(sz.x, sz.y)
	if minD <= 0.5 {
		return vec4(0, 0, 0, 0)
	}

	// Normalized sphere coordinates [-1, 1].
	p := (pos/sz)*2.0 - vec2(1.0, 1.0)
	r := length(p)

	// Antialiased circular mask.
	aa := max(1.35/minD, 0.014)
	alpha := 1.0 - smoothstep(1.0-aa, 1.0+aa*0.25, r)
	if alpha <= 0.0005 {
		return vec4(0, 0, 0, 0)
	}

	// Spherical projection for organic wrap around the orb.
	r2 := min(r*r, 1.0)
	z := sqrt(max(0.0, 1.0-r2))
	sp := p / (0.64 + 0.56*z)

	// Deterministic per-voice orientation and phase offsets from Seed.
	t := Time
	rot0 := Seed*0.6180339 + t*0.18
	u := rot2(rot0) * sp
	off := vec2(sin(Seed*1.37)*2.2, cos(Seed*0.89)*2.2)

	// Two-stage domain-warped fluid flow.
	amp := 0.58 + 0.14*Energy
	q := vec2(
		sin(u.y*1.75+t*0.85+off.x)+cos(u.x*1.35-t*0.55+off.y)*0.65,
		cos(u.x*1.65-t*0.75+off.y)+sin(u.y*1.45+t*0.62-off.x)*0.65,
	)
	u2 := rot2(0.75-t*0.14) * (u + q*amp)
	w := vec2(
		sin(u2.y*2.05-t*0.95+off.y*0.7)+0.5*cos(u2.x*1.85+t*0.65),
		cos(u2.x*1.95+t*0.88-off.x*0.7)+0.5*sin(u2.y*1.75-t*0.58),
	)

	// Smooth organic blending weights across 4 harmonized palette colors.
	f1 := 0.5 + 0.5*sin(u2.x*1.55+w.x*1.35+t*0.42+Seed*0.31)
	f2 := 0.5 + 0.5*cos(u2.y*1.45-w.y*1.25-t*0.36+Seed*0.53)
	f3 := 0.5 + 0.5*sin((u2.x-u2.y)*1.25+w.x*0.95+w.y*0.85+t*0.52)

	m1 := smoothstep(0.14, 0.86, f1)
	m2 := smoothstep(0.18, 0.88, f2)
	m3 := smoothstep(0.32, 0.94, f3)

	col := mix(C0, C1, m1)
	col = mix(col, C2, m2*0.82)
	col = mix(col, C3, m3*(0.52+0.12*Energy))

	// 3D liquid-glass sphere shading.
	n := normalize(vec3(p.x, p.y, z+0.001))
	lightDir := normalize(vec3(-0.44, -0.50, 0.74))
	halfDir := normalize(lightDir + vec3(0.0, 0.0, 1.0))

	diff := clamp(dot(n, lightDir), 0.0, 1.0)
	// Gentle bottom-right depth shading + bright core translucency.
	shade := 0.80 + 0.24*diff + 0.06*z
	col = col * shade

	// Broad velvety off-center specular glow (liquid sphere feel).
	spec := pow(max(dot(n, halfDir), 0.0), 8.5) * (0.18 + 0.05*Energy)
	specTight := pow(max(dot(n, halfDir), 0.0), 28.0) * 0.07
	col = col + mix(C3, vec3(1.0, 1.0, 1.0), 0.55)*(spec+specTight)

	// Soft fresnel rim glow so the orb reads cleanly on both light & dark themes.
	rim := pow(1.0-z, 2.35)
	rimTint := mix(C3, vec3(1.0, 1.0, 1.0), 0.35)
	col = col + rimTint*rim*(0.20+0.08*Energy)
	// Subtle outer edge grounding for crispness.
	edgeDark := smoothstep(0.76, 1.0, r)
	col = col * (1.0 - 0.12*edgeDark*(1.0-diff))

	// Delicate frosted film grain, attenuated on small 18px icons to stay clean.
	grainScale := smoothstep(14.0, 42.0, minD)
	grainAmt := 0.018 + 0.044*grainScale
	g := (hash21(dst.xy+vec2(Seed*17.3, Seed*31.7)) - 0.5) * grainAmt
	col = clamp(col+vec3(g, g, g), 0.0, 1.0)

	return vec4(col*alpha, alpha)
}
`)

// Pre-resolved uniform handles for zero-reflection updates.
var (
	orbUTime   = voiceOrbShader.Uniform("Time")
	orbUSeed   = voiceOrbShader.Uniform("Seed")
	orbUEnergy = voiceOrbShader.Uniform("Energy")
	orbUC0     = voiceOrbShader.Uniform("C0")
	orbUC1     = voiceOrbShader.Uniform("C1")
	orbUC2     = voiceOrbShader.Uniform("C2")
	orbUC3     = voiceOrbShader.Uniform("C3")
)

// voiceOrbPalettes holds 12 curated 4-color harmonious palettes (deep base,
// vivid mid, secondary accent, luminous highlight) tuned for both light and
// dark themes.
var voiceOrbPalettes = [12][4]s.Color{
	// 0: Solar Amber (暖橘金)
	{s.RGB(217, 72, 15), s.RGB(255, 122, 26), s.RGB(255, 183, 3), s.RGB(255, 229, 153)},
	// 1: Coral Bloom (珊瑚粉紫)
	{s.RGB(190, 38, 108), s.RGB(255, 94, 126), s.RGB(255, 150, 113), s.RGB(255, 209, 220)},
	// 2: Oceanic Teal (深海青蓝)
	{s.RGB(11, 61, 145), s.RGB(30, 120, 255), s.RGB(0, 194, 209), s.RGB(168, 240, 245)},
	// 3: Emerald Mint (翡翠薄荷)
	{s.RGB(13, 110, 82), s.RGB(16, 185, 129), s.RGB(45, 212, 191), s.RGB(185, 246, 232)},
	// 4: Sunset Magenta (日落品红)
	{s.RGB(91, 33, 182), s.RGB(217, 70, 239), s.RGB(251, 113, 133), s.RGB(251, 207, 232)},
	// 5: Terracotta Glow (琥珀赤陶)
	{s.RGB(154, 52, 18), s.RGB(234, 88, 12), s.RGB(251, 146, 60), s.RGB(254, 215, 170)},
	// 6: Lavender Mist (薰衣草紫)
	{s.RGB(67, 56, 202), s.RGB(139, 92, 246), s.RGB(192, 132, 252), s.RGB(233, 213, 255)},
	// 7: Glacier Azure (冰川天青)
	{s.RGB(29, 78, 216), s.RGB(56, 189, 248), s.RGB(103, 232, 249), s.RGB(207, 250, 254)},
	// 8: Magma Ember (熔岩红橙)
	{s.RGB(159, 18, 57), s.RGB(244, 63, 94), s.RGB(249, 115, 22), s.RGB(253, 224, 71)},
	// 9: Forest Lime (森绿青柠)
	{s.RGB(22, 101, 52), s.RGB(34, 197, 94), s.RGB(163, 230, 53), s.RGB(236, 252, 203)},
	// 10: Rose Peach (玫瑰金桃)
	{s.RGB(190, 24, 93), s.RGB(244, 114, 182), s.RGB(253, 186, 116), s.RGB(255, 228, 230)},
	// 11: Cobalt Violet (钴蓝电紫)
	{s.RGB(30, 58, 138), s.RGB(59, 130, 246), s.RGB(168, 85, 247), s.RGB(221, 214, 254)},
}

// voiceOrbKey returns the stable identity key for a voice orb: ID when set,
// otherwise Name, falling back to a constant sentinel.
func voiceOrbKey(id, name string) string {
	if id != "" {
		return id
	}
	if name != "" {
		return name
	}
	return "voice"
}

// voiceOrbIdentity deterministically maps a voice key (via 64-bit FNV-1a)
// to one of the 12 curated palettes and a unique initial shader phase seed.
func voiceOrbIdentity(id, name string) (paletteIdx int, seed float32) {
	key := voiceOrbKey(id, name)
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	sum := h.Sum64()
	paletteIdx = int(sum % uint64(len(voiceOrbPalettes)))
	// Derive an independent seed in [0, 20*pi) from upper bits.
	hi := uint32((sum >> 24) & 0xFFFF)
	seed = float32(hi) / 65535.0 * float32(20*math.Pi)
	return paletteIdx, seed
}

// voiceOrbOpts configures a voice avatar / GPU fluid orb.
type voiceOrbOpts struct {
	ID      string           // stable voice id (archetype id or saved voice id)
	Name    string           // display name (fallback key + accessibility label)
	Img     *ui.Bitmap       // user custom portrait; if non-nil, renders image instead of orb
	Size    float32          // diameter in DIPs at 100% scale (default 32)
	Playing bool             // voice preview is actively playing (lively flow)
	Ambient bool             // hero/detail orb (gentle continuous drift)
	Hover   *ui.Signal[bool] // optional external hover signal from parent card/row
}

const (
	orbVelPlaying float32 = 1.45
	orbVelHover   float32 = 0.85
	orbVelAmbient float32 = 0.34
	orbVelStop    float32 = 0.015
	orbPhaseWrap  float32 = 1000.0
)

// orbAnimState holds per-orb animation phase and velocity for smooth
// acceleration/deceleration without triggering view rebuilds.
type orbAnimState struct {
	phase  float32
	vel    float32
	energy float32
	last   time.Time
}

// voiceAvatar renders a voice avatar using the current active app context.
func voiceAvatar(opts voiceOrbOpts) ui.Element {
	return headerNav.app.voiceOrb(opts)
}

// voiceOrb renders either the user's custom portrait (when opts.Img != nil)
// or an ElevenLabs-style GPU fluid sphere with Scheme A tiered motion.
func (a *app) voiceOrb(opts voiceOrbOpts) ui.Element {
	c := ui.Current()
	t := curTheme(c)
	size := opts.Size
	if size <= 0 {
		size = listThumbD
	}
	d := px(t, size)

	if opts.Img != nil {
		return ui.Avatar(opts.Name, opts.Img).Style(
			s.Width(d), s.Height(d), s.Radius(d/2), s.NoShrink(true),
		)
	}

	key := voiceOrbKey(opts.ID, opts.Name)
	palIdx, seed := voiceOrbIdentity(opts.ID, opts.Name)
	pal := voiceOrbPalettes[palIdx]

	vals := voiceOrbShader.NewValues().
		Float(orbUSeed, seed).
		Color(orbUC0, pal[0]).
		Color(orbUC1, pal[1]).
		Color(orbUC2, pal[2]).
		Color(orbUC3, pal[3])

	st := &orbAnimState{}
	if a != nil && a.orbPhase != nil {
		st.phase = a.orbPhase[key]
	}

	selfHover := ui.NewSignal(false)
	hiddenSig := orbHiddenSignal(a, c)

	box := ui.Box().Style(
		s.Width(d), s.Height(d), s.Radius(d/2), s.NoShrink(true),
	).Role(ui.RoleImage).Label(opts.Name)

	box.OnHover(func(in bool) {
		selfHover.Set(in)
	})

	playing := opts.Playing
	ambient := opts.Ambient
	extHover := opts.Hover

	box.Draw(func(p *ui.Painter, r ui.Rect) {
		hidden := hiddenSig != nil && hiddenSig.Peek()
		off := motionOff(a) || p.ReduceMotion() || hidden

		hovered := selfHover.Peek() || (extHover != nil && extHover.Peek())
		var targetVel, targetEnergy float32
		if !off {
			switch {
			case playing:
				targetVel, targetEnergy = orbVelPlaying, 1.0
			case hovered:
				targetVel, targetEnergy = orbVelHover, 0.55
			case ambient:
				targetVel, targetEnergy = orbVelAmbient, 0.20
			}
		}

		now := p.Now()
		if off {
			st.vel = 0
			st.energy = 0
			st.last = time.Time{}
		} else if targetVel > 0 || st.vel > 0 {
			var dt float32
			if !st.last.IsZero() {
				sec := float32(now.Sub(st.last).Seconds())
				if sec > 0 {
					dt = min(sec, 0.1)
				}
			}
			st.last = now
			if dt > 0 {
				blend := min(float32(1), dt*7.5)
				st.vel += (targetVel - st.vel) * blend
				st.energy += (targetEnergy - st.energy) * min(float32(1), dt*6.0)
				if targetVel == 0 && st.vel < orbVelStop {
					st.vel = 0
					st.energy = 0
				}
				st.phase += st.vel * dt
				if st.phase >= orbPhaseWrap {
					st.phase -= orbPhaseWrap
				}
				if a != nil {
					if a.orbPhase == nil {
						a.orbPhase = make(map[string]float32, 16)
					} else if len(a.orbPhase) > 256 {
						clear(a.orbPhase)
					}
					a.orbPhase[key] = st.phase
				}
			} else if targetVel > 0 && st.vel == 0 {
				// First active frame: kick off with a small initial velocity
				// so AnimationFrame is scheduled for the next vsync.
				st.vel = targetVel * 0.25
				st.energy = targetEnergy * 0.25
			}
			if st.vel > 0 || targetVel > 0 {
				p.AnimationFrame()
			} else {
				st.last = time.Time{}
			}
		} else {
			st.last = time.Time{}
		}

		vals.Float(orbUTime, st.phase).Float(orbUEnergy, st.energy)
		voiceOrbShader.Draw(p, r, shader.Options{Values: vals})
	})

	// Wake a repaint on hover change or window unhide without rebuilding any
	// parent view or touching app state.
	ui.Effect(func() {
		h := selfHover.Get()
		if extHover != nil && extHover.Get() {
			h = true
		}
		hidden := hiddenSig != nil && hiddenSig.Get()
		if hidden {
			return
		}
		if h || playing || ambient {
			box.Repaint()
		}
	})

	return box
}

// orbHiddenSignal returns the reactive hidden-window signal for c.
func orbHiddenSignal(a *app, c *ui.Context) ui.Reader[bool] {
	if a != nil && c == a.uiCtx && a.refresh.hidden != nil {
		return a.refresh.hidden
	}
	if c != nil {
		return c.WindowHidden()
	}
	return nil
}
