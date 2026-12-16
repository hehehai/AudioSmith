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

	// Subtle velvety sphere depth (muted mineral/oil-paint feel, never overexposed).
	n := normalize(vec3(p.x, p.y, z+0.001))
	lightDir := normalize(vec3(-0.42, -0.48, 0.76))
	halfDir := normalize(lightDir + vec3(0.0, 0.0, 1.0))

	diff := clamp(dot(n, lightDir), 0.0, 1.0)
	shade := 0.76 + 0.22*diff + 0.03*z
	col = col * shade

	// Restrained soft sheen instead of bright plastic specular.
	spec := pow(max(dot(n, halfDir), 0.0), 7.0) * (0.07 + 0.03*Energy)
	specTight := pow(max(dot(n, halfDir), 0.0), 22.0) * 0.025
	col = col + mix(C3, vec3(0.95, 0.96, 0.98), 0.28)*(spec+specTight)

	// Gentle atmospheric edge lift + subtle outer grounding for crispness.
	rim := pow(1.0-z, 2.6)
	rimTint := mix(C2, C3, 0.55)
	col = col + rimTint*rim*(0.08+0.04*Energy)
	edgeDark := smoothstep(0.72, 1.0, r)
	col = col * (1.0 - 0.18*edgeDark*(1.0-diff*0.65))

	// Delicate frosted film grain, attenuated on small 18px icons to stay clean.
	grainScale := smoothstep(14.0, 42.0, minD)
	grainAmt := 0.012 + 0.026*grainScale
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

// voiceOrbPalettes holds 12 curated low-saturation mineral, botanical, and
// atmospheric 4-color palettes inspired by ElevenLabs' voice library (deep
// shadow, rich muted body, complementary mist, soft highlight).
var voiceOrbPalettes = [12][4]s.Color{
	// 0: Smoked Burgundy (烟熏酒红)
	{s.RGB(38, 22, 26), s.RGB(112, 48, 54), s.RGB(148, 92, 96), s.RGB(186, 162, 158)},
	// 1: Deep Pine (深墨松绿)
	{s.RGB(20, 38, 32), s.RGB(48, 86, 70), s.RGB(94, 134, 116), s.RGB(164, 188, 176)},
	// 2: Burnished Umber (焦糖琥珀)
	{s.RGB(34, 20, 14), s.RGB(110, 56, 28), s.RGB(154, 92, 54), s.RGB(194, 156, 124)},
	// 3: Terracotta Sage (赤陶鼠尾草)
	{s.RGB(36, 66, 60), s.RGB(174, 94, 58), s.RGB(92, 130, 114), s.RGB(202, 166, 136)},
	// 4: Soft Periwinkle (淡雾蓝紫)
	{s.RGB(112, 140, 186), s.RGB(164, 150, 202), s.RGB(142, 182, 214), s.RGB(210, 216, 232)},
	// 5: Slate Mist (雾霾钢蓝)
	{s.RGB(34, 48, 56), s.RGB(78, 106, 118), s.RGB(126, 118, 108), s.RGB(178, 190, 194)},
	// 6: Muted Cobalt (柔雾钴蓝)
	{s.RGB(62, 92, 154), s.RGB(106, 138, 194), s.RGB(136, 156, 206), s.RGB(190, 204, 232)},
	// 7: Mineral Olive (矿石冷灰)
	{s.RGB(44, 54, 48), s.RGB(118, 126, 118), s.RGB(162, 172, 164), s.RGB(202, 208, 204)},
	// 8: Smoked Bronze (青铜暗金)
	{s.RGB(34, 30, 22), s.RGB(104, 88, 48), s.RGB(150, 124, 74), s.RGB(192, 174, 136)},
	// 9: Charcoal Plum (烟熏炭紫)
	{s.RGB(36, 32, 42), s.RGB(74, 68, 84), s.RGB(118, 110, 130), s.RGB(172, 170, 182)},
	// 10: Deep Cocoa (勃艮第可可)
	{s.RGB(38, 24, 26), s.RGB(96, 52, 50), s.RGB(138, 94, 88), s.RGB(180, 154, 150)},
	// 11: Misty Jade (灰青黛玉)
	{s.RGB(30, 52, 54), s.RGB(76, 116, 114), s.RGB(130, 164, 160), s.RGB(184, 202, 200)},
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
		size = 28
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
