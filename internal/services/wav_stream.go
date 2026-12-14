package services

import (
	"context"
	"io"
	"os"

	"github.com/hehehai/AudioSmith/internal/dsp/resample"
	"github.com/hehehai/AudioSmith/internal/dsp/wav"
)

// eachBlock reads a WAV file in blocks.
func eachBlock(ctx context.Context, path string, fn func([]float32) error) error {
	rd, f, err := openWAVStream(path, false)
	if err != nil {
		return err
	}
	defer f.Close()
	return readBlocks(ctx, rd.Format().Channels, rd.Read, fn)
}

func readBlocks(ctx context.Context, ch int, read func([]float32) (int, error), fn func([]float32) error) error {
	buf := make([]float32, 16384*ch)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := read(buf)
		if n > 0 {
			if err := fn(buf[:n]); err != nil {
				return err
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// streamWAV writes audio atomically, keeping the original rate and channels
// when unspecified. Skip the resampler and remix buffers when only the bit
// depth changes. Cancellation or a failed read never publishes a partial file.
func streamWAV(ctx context.Context, src resample.Source, path string, fm wav.Format, opt wav.Options) (int64, error) {
	in := src.Format()
	if fm.Rate <= 0 {
		fm.Rate = in.Rate
	}
	if fm.Channels <= 0 {
		fm.Channels = in.Channels
	}
	w, err := wav.Create(path, fm, opt)
	if err != nil {
		return 0, err
	}
	defer w.Abort()
	if err := streamSamples(ctx, src, fm, w.Write); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	return w.Frames(), w.Close()
}

// streamSamples converts one pass of src to fm's rate and channels.
func streamSamples(ctx context.Context, src resample.Source, fm wav.Format, emit func([]float32) error) error {
	in := src.Format()
	if fm.Rate == in.Rate && fm.Channels == in.Channels {
		return readBlocks(ctx, fm.Channels, src.Read, emit)
	}
	_, err := resample.Stream(src, fm.Rate, fm.Channels, resample.Good, func(s []float32) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return emit(s)
	})
	return err
}

// ConvertWAV writes src to dst as a WAV of bits (16 with dither, 24, 32 float).
func ConvertWAV(ctx context.Context, src, dst string, bits int) error {
	rd, f, err := openWAVStream(src, false)
	if err != nil {
		return err
	}
	return reencodeWAV(ctx, rd, f, dst, encodingOf(bits))
}

// reencodeWAV takes ownership of f. For in-place conversion on Windows
// release the input before the atomic rename in out.Close.
func reencodeWAV(ctx context.Context, rd *wav.Reader, f io.Closer, dst string, enc wav.Encoding) error {
	fm := rd.Format()
	opt := wav.Options{Dither: enc == wav.PCM16 && fm.Encoding != wav.PCM16}
	fm.Encoding = enc
	out, err := wav.Create(dst, fm, opt)
	if err != nil {
		f.Close()
		return err
	}
	defer out.Abort()
	err = readBlocks(ctx, fm.Channels, rd.Read, out.Write)
	f.Close()
	if err != nil {
		return err
	}
	return out.Close()
}

// openWAVStream optionally bounds a regular file by its actual sample data,
// even with a streamed header. Direct reads also work on pipes (no seek).
func openWAVStream(src string, bounded bool) (*wav.Reader, io.Closer, error) {
	if bounded {
		f, err := wav.Open(src)
		if err != nil {
			return nil, nil, err
		}
		rd, err := f.Stream(0, -1)
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		return rd, f, nil
	}
	f, err := os.Open(src)
	if err != nil {
		return nil, nil, err
	}
	rd, err := wav.NewReader(f)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return rd, f, nil
}
