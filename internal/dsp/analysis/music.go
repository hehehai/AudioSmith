package analysis

// Music runs a linked stereo spectral equalizer and measures the unprocessed
// mix in the same pass. No center extraction or noise gate: a bright harmonic
// may be intentional. The gain mask affects both channels identically.

import (
	"context"
	"math"

	"github.com/hehehai/AudioSmith/internal/dsp"
)

// Tone controls are fractions (0..1); the zero value is transparent.
type Tone struct {
	Resonance, DeEss, Soften, Presence float64
}

// MusicScan contains observations, not judgements. NarrowHz is the loudest
// conspicuous local peak; QuietSeconds is the longest run below −60 dBFS.
type MusicScan struct {
	Seconds, QuietAt, QuietSeconds, TailSeconds float64
	FullScale                                   int
	FirstFullScale                              float64
	NarrowAt, NarrowHz, ContrastDB              float64
}

type toneBin struct {
	hz, focus, high, eq, smooth float64
}

type musicFFT struct {
	f                      *fft
	rate, ch, hop          int
	tone                   Tone
	buf, sum, spec         []complex128 // L + i·R
	weight, w, power, mask []float64
	bins                   []toneBin
	kernel                 [8]float64
	peak                   float64
	scan                   MusicScan
}

func ramp(v, lo, hi float64) float64 { return min(1, max(0, (v-lo)/(hi-lo))) }

func newMusicFFT(rate, ch int, tone Tone) *musicFFT {
	// ~43 ms Hann, 10 ms stride (2048/480 at 48 kHz).
	n := nextPow2(rate / 32)
	m := &musicFFT{f: newFFT(n), rate: rate, ch: ch, hop: rate / 100, tone: tone,
		buf: make([]complex128, n), sum: make([]complex128, n), spec: make([]complex128, n),
		weight: make([]float64, n), w: hann(n), power: make([]float64, n/2+1),
		mask: make([]float64, n/2+1), bins: make([]toneBin, n/2+1)}
	for i := range m.kernel {
		m.kernel[i] = math.Exp(-float64(i*i) / 15)
	}
	for i := range m.bins {
		hz := float64(i*rate) / float64(n)
		focus := ramp(hz, 1650, 2350) * (1 - ramp(hz, 4550, 6050))
		// Gentle high shelf, and (only for vocals) less lower-mid build-up
		// and a broad lift around 1.4 kHz. This is EQ on the mix, not a stem.
		body := ramp(hz, 120, 310) * (1 - ramp(hz, 380, 750))
		voice := ramp(hz, 650, 1250) * (1 - ramp(hz, 1650, 2750))
		eq := tone.Soften*(1.8*ramp(hz, 6500, 12000)+focus*.65) + tone.Presence*(.85*body-1.6*voice)
		m.bins[i] = toneBin{hz: hz, focus: focus, high: ramp(hz, 4100, 6500), eq: eq}
	}
	return m
}

func energy(x complex128) float64 { return real(x)*real(x) + imag(x)*imag(x) }

// window estimates a mask from unmodified power, smooths it in frequency
// and time, and overlap-adds into sum. start may be negative (zero padding).
func (m *musicFFT) window(start int) {
	n := len(m.buf)
	for i, v := range m.buf {
		m.spec[i] = v * complex(m.w[i], 0)
	}
	m.f.transform(m.spec)
	var hi, mid float64
	for i, b := range m.bins {
		// Packing two real channels into one FFT: the cross terms in the
		// conjugate bin pair cancel. Normalize by sum(Hann)^2.
		p := (energy(m.spec[i]) + energy(m.spec[(n-i)%n])) * 2 / float64(n*n)
		if m.ch == 1 {
			p *= 2
		}
		m.power[i] = p
		if b.hz > 5300 {
			hi += p
		} else if b.hz > 350 && b.hz < 4500 {
			mid += p
		}
	}
	clear(m.mask)
	for i := 14; i < len(m.bins)-13; i++ {
		b, p := m.bins[i], m.power[i]
		if b.hz < 1650 || p < 2.5e-7 {
			continue
		}
		// Neighborhood mean excluding ±3 bins. A bright *band* is not a
		// resonance. Protect quiet harmonics and cap reduction at 4.5 dB.
		var bg float64
		for k := 4; k <= 13; k++ {
			bg += m.power[i-k] + m.power[i+k]
		}
		if p < 7.94*bg/20 {
			continue
		}
		contrast := 10 * math.Log10(p/(bg/20+1e-18))
		if b.hz >= 2500 && contrast >= 15 && p > m.peak && p >= m.power[i-1] && p >= m.power[i+1] {
			m.peak = p
			m.scan.NarrowHz = b.hz
			m.scan.ContrastDB = contrast
			m.scan.NarrowAt = float64(max(0, start+n/2)) / float64(m.rate)
		}
		if b.focus == 0 {
			continue
		}
		depth := m.tone.Resonance * b.focus * min(4.5, max(0, (contrast-9)*.34)) * ramp(10*math.Log10(p), -66, -44)
		for j, k := range m.kernel {
			m.mask[i+j] = max(m.mask[i+j], depth*k)
			m.mask[i-j] = max(m.mask[i-j], depth*k)
		}
	}
	// Attenuate sibilance according to both absolute HF energy and its
	// excess over the mid band. No treble pumping below the noise floor.
	hi = 10 * math.Log10(hi/3+1e-18)
	mid = 10 * math.Log10(mid/3+1e-18)
	hiss := min(4.5, max(0, .35*(hi+45)+.15*(hi-mid+11))) * ramp(hi, -55, -40) * m.tone.DeEss
	for i := range m.bins {
		b := &m.bins[i]
		delta := m.mask[i] + b.high*hiss - b.smooth
		if delta > 0 {
			b.smooth += .66 * delta
		} else {
			b.smooth += .105 * delta
		}
		if d := b.smooth + b.eq; d != 0 {
			g := complex(math.Exp(-d*(math.Ln10/20)), 0)
			m.spec[i] *= g
			if i > 0 && i < n/2 {
				m.spec[n-i] *= g
			}
		}
	}
	// Inverse via forward transform, time reversal and 1/N normalization.
	m.f.transform(m.spec)
	for i, w := range m.w {
		m.sum[i] += m.spec[(n-i)%n] * complex(w/float64(n), 0)
		m.weight[i] += w * w
	}
}

// Music processes a known frame count of mono/stereo PCM (16–96 kHz).
// read fills each interleaved slice; write consumes it without retaining it.
// Memory is bounded by one window plus scratch, independent of duration.
func Music(ctx context.Context, rate, ch, frames int, tone Tone, read, write func([]float32) error) (MusicScan, error) {
	if rate < 16000 || rate > 96000 || ch < 1 || ch > 2 || frames <= 0 {
		return MusicScan{}, dsp.ErrFormat
	}
	for _, v := range []float64{tone.Resonance, tone.DeEss, tone.Soften, tone.Presence} {
		if !(v >= 0 && v <= 1) {
			return MusicScan{}, dsp.ErrFormat
		}
	}
	m := newMusicFFT(rate, ch, tone)
	n, h := len(m.buf), m.hop
	sample := make([]float32, h*ch)
	seconds := func(frame int) float64 { return float64(frame) / float64(rate) }
	quiet, longest := 0, 0
	for start := -n + h; start < frames; start += h {
		if err := ctx.Err(); err != nil {
			return MusicScan{}, err
		}
		from := start + n - h
		next := m.buf[n-h:]
		clear(next)
		if from < frames {
			count := min(h, frames-from)
			if err := read(sample[:count*ch]); err != nil {
				return MusicScan{}, err
			}
			for i := range count {
				l, r := float64(sample[i*ch]), float64(sample[i*ch+ch-1])
				amp := max(math.Abs(l), math.Abs(r))
				if !(amp <= 16) {
					return MusicScan{}, dsp.ErrFormat
				}
				if amp >= .99996 {
					if m.scan.FullScale == 0 {
						m.scan.FirstFullScale = seconds(from + i)
					}
					m.scan.FullScale++
				}
				if amp < .001 {
					quiet++
					if quiet > longest {
						longest = quiet
						m.scan.QuietAt = seconds(from + i + 1 - quiet)
					}
				} else {
					quiet = 0
				}
				if ch == 1 {
					r = 0
				}
				next[i] = complex(l, r)
			}
		}
		m.window(start)
		lo, hi := max(0, -start), min(h, frames-start)
		if hi > lo {
			for i := lo; i < hi; i++ {
				sample[i*ch] = float32(real(m.sum[i]) / m.weight[i])
				if ch == 2 {
					sample[i*ch+1] = float32(imag(m.sum[i]) / m.weight[i])
				}
			}
			if err := write(sample[lo*ch : hi*ch]); err != nil {
				return MusicScan{}, err
			}
		}
		copy(m.buf, m.buf[h:])
		copy(m.sum, m.sum[h:])
		copy(m.weight, m.weight[h:])
		clear(m.sum[n-h:])
		clear(m.weight[n-h:])
	}
	m.scan.Seconds = seconds(frames)
	m.scan.QuietSeconds = seconds(longest)
	m.scan.TailSeconds = seconds(quiet)
	m.scan.NarrowAt = min(m.scan.NarrowAt, m.scan.Seconds)
	return m.scan, nil
}
