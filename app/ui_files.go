package main

// Shared file dialogs (cleanup #140). The open and save panels block, so
// they run on a goroutine of their own; the choice comes back on the UI
// thread (a.post). A cancel or an error does nothing. Parent defaults to
// the window.

import (
	"path/filepath"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
)

// fileTypes is a dialog filter of one entry: name over exts (no dots).
func fileTypes(name string, exts ...string) []mygo.FileFilter {
	return []mygo.FileFilter{{Name: name, Extensions: exts}}
}

// openFile asks for a file (or a folder, with o.Directory) and hands the
// first one chosen to fn.
func (a *app) openFile(o mygo.OpenDialogOptions, fn func(path string)) {
	a.openFiles(o, func(paths []string) { fn(paths[0]) })
}

// openFiles asks for files (set o.Multiple for more than one) and hands
// those chosen to fn; fn is not called when none is.
func (a *app) openFiles(o mygo.OpenDialogOptions, fn func(paths []string)) {
	if o.Parent == nil {
		o.Parent = a.win
	}
	go func() {
		paths, err := mygo.Dialog.Open(o)
		if err != nil || len(paths) == 0 {
			return
		}
		a.post(func() { fn(paths) })
	}()
}

// saveFile asks where to save and hands the path to fn.
func (a *app) saveFile(o mygo.SaveDialogOptions, fn func(dst string)) {
	if o.Parent == nil {
		o.Parent = a.win
	}
	go func() {
		dst, err := mygo.Dialog.Save(o)
		if err != nil || dst == "" {
			return
		}
		a.post(func() { fn(dst) })
	}()
}

// saveFileOr is saveFile with a test seam: without a window (tests) no
// dialog shows and fn gets testDir/o.DefaultPath at once, or is not
// called when testDir is "".
func (a *app) saveFileOr(testDir string, o mygo.SaveDialogOptions, fn func(dst string)) {
	if a.win == nil {
		if testDir != "" {
			fn(filepath.Join(testDir, o.DefaultPath))
		}
		return
	}
	a.saveFile(o, fn)
}

// ensureExt appends ".<ext>" to dst when dst has no extension yet.
func ensureExt(dst, ext string) string {
	if ext != "" && filepath.Ext(dst) == "" {
		return dst + "." + ext
	}
	return dst
}

// toastExport posts either "Export failed: <err>" or okMsg to the UI thread.
func (a *app) toastExport(err error, okMsg string) {
	a.post(func() {
		if err != nil {
			a.toastWarn(i18n.T("Export failed: %v", err))
		} else {
			a.toast(okMsg)
		}
	})
}

// exportInBackground runs write in the background, then toasts okMsg or
// "Export failed: <err>".
func (a *app) exportInBackground(okMsg string, write func() error) {
	a.background(func() {
		a.toastExport(write(), okMsg)
	})
}

// writeInBackground runs write(dst) in the background, then toasts "Saved <name>"
// or the error.
func (a *app) writeInBackground(dst string, write func(dst string) error) {
	a.exportInBackground(i18n.T("Saved %s", filepath.Base(dst)), func() error {
		return write(dst)
	})
}

// exportCopy saves a copy of src where the user chooses, proposing name
// (in tests: into isoSaveDir). With filters, a path typed without an
// extension gets the first filter's first one.
func (a *app) exportCopy(src, name string, filters []mygo.FileFilter) {
	o := mygo.SaveDialogOptions{Title: i18n.T("Save audio as"), DefaultPath: name, Filters: filters}
	a.saveFileOr(isoSaveDir, o, func(dst string) {
		if len(filters) > 0 && len(filters[0].Extensions) > 0 {
			dst = ensureExt(dst, filters[0].Extensions[0])
		}
		a.writeInBackground(dst, func(dst string) error { return copyFile(src, dst) })
	})
}

// dropZone makes zone a drop target for files: a dashed border, the
// accent while files are dragged over it; drop gets what is dropped on
// it.
func dropZone(t *ui.Theme, zone ui.Element, drop func(paths []string)) ui.Element {
	k := tok(t)
	over := ui.NewSignal(false)
	zone.Style(
		s.BorderStyle(s.Dashed),
		s.Dynamic(func() s.Attr {
			if over.Get() {
				return s.Of(s.BorderWidth(2), s.BorderColor(k.Accent), s.Background(k.AccentSoft))
			}
			return s.Of(s.BorderWidth(1), s.BorderColor(k.G[5]))
		}),
	).OnFileDragOver(func(in bool) {
		over.Set(in)
	}).OnFileDrop(func(files []string) {
		over.Set(false)
		if len(files) > 0 && drop != nil {
			drop(files)
		}
	})
	return zone
}
