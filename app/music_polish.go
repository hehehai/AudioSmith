package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
)

// One dialog owns one preview pair and at most one running operation. It
// pins the chosen input, independent of newly generated takes and the editor.
type musicPolishDialog struct {
	source           core.Take
	opt              core.MusicPolish
	preview          *services.MusicPreview
	lyrics           *services.LyricCheck
	original, adjust bool
	cancel           context.CancelFunc
	off              func()
	status, problem  string
}

func (a *app) openMusicPolish(tk *core.Take) {
	if tk == nil || a.lib == nil || a.lib.svc.Music == nil {
		return
	}
	a.closeMusicPolish()
	d := &musicPolishDialog{source: *tk, opt: services.MusicPreset(services.MusicSoft)}
	a.musicPolish = d
	if a.win != nil {
		d.off = a.win.OnClosed(a.closeMusicPolish)
	}
	if a.currentPage() != "music" {
		a.navigate("/music")
	}
	a.musicLastID = tk.ID
	a.previewPolish(d)
}

func (a *app) closeMusicPolish() {
	d := a.musicPolish
	if d == nil {
		return
	}
	a.musicPolish = nil
	if d.off != nil {
		d.off()
	}
	if d.cancel != nil {
		d.cancel()
	}
	a.discardPolish(d)
}

func (a *app) discardPolish(d *musicPolishDialog) {
	if p := d.preview; p != nil {
		if a.pl.Current() == p.Path(true) || a.pl.Current() == p.Path(false) {
			a.pl.Stop()
		}
		d.preview = nil
		a.background(p.Close)
	}
}

// Discard stale work on Escape, cancellation or a new session. Only a
// successful save commits independently of the dialog (TakeCreated).
func (a *app) polishWork(d *musicPolishDialog, status string, work func(context.Context) (func(), error)) {
	if d.cancel != nil || a.musicPolish != d {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.status, d.cancel, d.problem = status, cancel, ""
	a.bump()
	a.async(func() {
		done, err := work(ctx)
		a.post(func() {
			defer cancel()
			d.status, d.cancel = "", nil
			if a.musicPolish != d || ctx.Err() != nil {
				if done != nil {
					done()
				}
				return
			}
			switch {
			case errors.Is(err, context.Canceled):
			case errors.Is(err, core.ErrNotDownloaded):
				d.problem = i18n.T("No local speech recognition model is installed. Nothing was downloaded.")
			case err != nil:
				d.problem = err.Error()
			default:
				done()
			}
		})
	})
}

func (a *app) previewPolish(d *musicPolishDialog) {
	if d.cancel != nil {
		return
	}
	a.discardPolish(d)
	opt, id, svc := d.opt, d.source.ID, a.lib.svc.Music
	tmp := filepath.Join(filepath.Dir(a.lib.peaks.Dir), "tmp")
	a.polishWork(d, i18n.T("Preparing matched previews…"), func(ctx context.Context) (func(), error) {
		p, err := svc.Preview(ctx, tmp, id, opt)
		if err != nil {
			return nil, err
		}
		return func() {
			if a.musicPolish != d || ctx.Err() != nil {
				a.background(p.Close)
				return
			}
			d.preview = p
		}, nil
	})
}

func (a *app) checkMusicLyrics(d *musicPolishDialog) {
	id, svc, sched := d.source.ID, a.lib.svc.Music, a.lib.sched
	repos := []string{catalog.Builtin().STTFor(d.source.Language, false).Repo}
	for _, e := range sttEntries() {
		if !e.IsExternal() && e.Repo != repos[0] {
			repos = append(repos, e.Repo)
		}
	}
	a.polishWork(d, i18n.T("Checking lyrics locally…"), func(ctx context.Context) (func(), error) {
		result, err := svc.CheckLyrics(ctx, sched, id, repos)
		if errors.Is(err, core.ErrInvalid) {
			err = errors.New(i18n.T("Not enough words to compare."))
		}
		return func() {
			if a.musicPolish == d && ctx.Err() == nil {
				d.lyrics = &result
			}
		}, err
	})
}

func (a *app) savePolish(d *musicPolishDialog, export bool) {
	p, svc := d.preview, a.lib.svc.Music
	a.polishWork(d, i18n.T("Saving…"), func(ctx context.Context) (func(), error) {
		tk, err := svc.SavePreview(ctx, p)
		return func() {
			if ctx.Err() != nil || a.musicPolish != d {
				return
			}
			a.closeMusicPolish()
			a.musicLastID = tk.ID
			if export {
				a.openExport(&tk)
			} else {
				a.toast(i18n.T("Saved a new take. The original is unchanged."))
			}
		}, err
	})
}

func (a *app) auditionPolish(d *musicPolishDialog, original bool, at *float64) {
	p := d.preview
	if p == nil {
		return
	}
	path := p.Path(original)
	cur := a.pl.Current()
	d.original = original
	if cur == path && at == nil {
		a.pl.ToggleCurrent()
		a.bump()
		return
	}
	pos := time.Duration(0)
	if cur == p.Path(true) || cur == p.Path(false) {
		pos = a.pl.Position()
	}
	if at != nil {
		pos = time.Duration(max(0, *at-.5) * float64(time.Second))
	}
	if cur != path || !a.pl.Active() {
		if err := a.pl.Toggle(path, path); err != nil {
			a.toastWarn(i18n.T("Could not play: %v", err))
			return
		}
	}
	if pos >= a.pl.Duration()-20*time.Millisecond {
		pos = 0
	}
	a.pl.SeekTo(pos)
	a.bump()
}
