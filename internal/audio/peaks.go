// Package audio is AudioSmith's sound handling in Go: waveform peaks (with
// a disk cache) and the streaming player today; the timeline mixer, peaks
// pyramid, loudness and QC analysis later (M1/M4).
//
// Imports: nothing internal. It wraps github.com/egoist/mygo/audio.
package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"strings"

	myaudio "github.com/egoist/mygo/audio"
)

// Peaks reads an audio file and returns n peak magnitudes (0–1), one per
// equal slice of the file, for drawing its waveform. It decodes the whole
// file, streaming when the decoder knows its length: call it off the UI
// thread, or use a PeakCache.
func Peaks(path string, n int) ([]float32, error) {
	return readPeaks(context.Background(), path, n)
}

func readPeaks(ctx context.Context, path string, n int) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	d, _, err := myaudio.NewDecoder(f)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return nil, nil
	}
	ch := max(d.Channels(), 1)
	buf := make([]float32, 8192*ch)
	total := d.Len()
	var out []float32
	if total >= int64(n) {
		out = make([]float32, n)
	}
	var frame int64
	bucket := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		k, err := d.Read(buf)
		for block := buf[:k-k%ch]; len(block) > 0; {
			if total < int64(n) {
				// Unknown length, or fewer frames than display columns.
				out = append(out, magnitude(block[:ch]))
				block = block[ch:]
				continue
			}
			// Frame i goes in floor(i*n/total). Find the next boundary
			// once per bucket instead of dividing for every input frame.
			count := len(block) / ch
			if bucket < n-1 {
				end := bucketEnd(bucket, n, total)
				if frame == end {
					bucket++
					continue
				}
				count = int(min(int64(count), end-frame))
			}
			out[bucket] = max(out[bucket], magnitude(block[:count*ch]))
			frame += int64(count)
			block = block[count*ch:]
		}
		if err != nil || k == 0 {
			break
		}
	}
	if total < int64(n) {
		return PeaksOf(out, n), nil
	}
	if frame == 0 {
		return nil, nil
	}
	if frame < total {
		// Shorter than announced: spread what there is over n peaks.
		if frame == bucketEnd(bucket, n, total) {
			bucket++
		}
		return PeaksOf(out[:max(1, bucket)], n), nil
	}
	return normalize(out), nil
}

// bucketEnd returns ceil((bucket+1)*total/n) even if the decoder reports
// a length near MaxInt64. The quotient cannot exceed total.
func bucketEnd(bucket, n int, total int64) int64 {
	hi, lo := bits.Mul64(uint64(bucket+1), uint64(total))
	end, rem := bits.Div64(hi, lo, uint64(n))
	if rem != 0 {
		end++
	}
	return int64(end)
}

func magnitude(samples []float32) float32 {
	var peak float32
	for _, v := range samples {
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
	}
	return peak
}

// PeaksOf reduces per-frame magnitudes to n peaks normalized to the loudest.
func PeaksOf(samples []float32, n int) []float32 {
	if n <= 0 || len(samples) == 0 {
		return nil
	}
	out := make([]float32, n)
	for i := range n {
		lo := i * len(samples) / n
		hi := max((i+1)*len(samples)/n, lo+1)
		var m float32
		for _, s := range samples[lo:min(hi, len(samples))] {
			m = max(m, s)
		}
		out[i] = m
	}
	return normalize(out)
}

func normalize(p []float32) []float32 {
	var top float32
	for _, v := range p {
		top = max(top, v)
	}
	if top > 0 {
		for i := range p {
			p[i] /= top
		}
	}
	return p
}

// PeakCache keeps waveform peaks on disk, one file per audio id
// (<Dir>/<id>.f32: N little-endian float32), so a waveform is decoded once.
// Audio is assumed immutable under its id. Safe for concurrent use; its
// methods do I/O, so call them off the UI thread.
type PeakCache struct {
	Dir string
	N   int // peaks per waveform
}

func (c PeakCache) path(id string) (string, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`+"\x00") {
		return "", fmt.Errorf("peaks: bad id %q", id)
	}
	return filepath.Join(c.Dir, id+".f32"), nil
}

// Get returns id's peaks from the cache, or computes them from audioPath
// and stores them. Silent or empty audio gives an empty, non-nil slice.
func (c PeakCache) Get(id, audioPath string) ([]float32, error) {
	return c.GetContext(context.Background(), id, audioPath)
}

// GetContext stops decoding between blocks when the caller cancels.
func (c PeakCache) GetContext(ctx context.Context, id, audioPath string) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := c.path(id)
	if err != nil {
		return nil, err
	}
	wantBytes := int64(4 * max(c.N, 0))
	if f, err := os.Open(path); err == nil {
		// Never allocate the size of an untrusted or damaged cache file.
		var data []byte
		var rerr error
		if fi, serr := f.Stat(); serr == nil && (fi.Size() == wantBytes || fi.Size() == 0) {
			data, rerr = io.ReadAll(io.LimitReader(f, wantBytes+1))
		} else if serr != nil {
			data, rerr = io.ReadAll(io.LimitReader(f, wantBytes+1))
		} else {
			rerr = io.ErrUnexpectedEOF
		}
		f.Close()
		if rerr == nil && (int64(len(data)) == wantBytes || len(data) == 0) {
			p := make([]float32, len(data)/4)
			for i := range p {
				p[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
			}
			return p, nil
		}
	}
	p, err := readPeaks(ctx, audioPath, c.N)
	if err != nil {
		return nil, err
	}
	if p == nil {
		p = []float32{}
	}
	data := make([]byte, 4*len(p))
	for i, v := range p {
		binary.LittleEndian.PutUint32(data[4*i:], math.Float32bits(v))
	}
	// A failed write only costs a decode next time.
	if err := os.MkdirAll(c.Dir, 0o755); err == nil {
		if tmp, err := os.CreateTemp(c.Dir, ".peaks-*"); err == nil {
			_, werr := tmp.Write(data)
			if cerr := tmp.Close(); werr == nil && cerr == nil && ctx.Err() == nil {
				if os.Rename(tmp.Name(), path) != nil {
					os.Remove(tmp.Name())
				}
			} else {
				os.Remove(tmp.Name())
			}
		}
	}
	return p, nil
}

// Remove deletes id's cached peaks, if any.
func (c PeakCache) Remove(id string) error {
	path, err := c.path(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
