package main

// Shared UI helpers for word-level timestamp alignment across Studio,
// Stories, Audiobook, Music, and Dubbing: reusable Advanced toggle with
// one-click aligner download prompt, jumping directly into /align with
// pre-aligned outputs, and exporting longform alignment files.

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/services"
)

// lfAlignExportDir is a test seam for saving longform alignment files without a native save panel.
var lfAlignExportDir string

// alignWordsRow renders the "Word-level timestamps" switch row bound directly
// to *on inside a page's Advanced section, plus a lightweight warning and
// one-click Download button when enabled and the aligner model is not on disk.
func (a *app) alignWordsRow(keyPrefix string, on *bool, locked bool, onChange func()) {
	formRow(keyPrefix+"-align-words-row", i18n.T("Word-level timestamps"), i18n.T("Automatically align every word after generating audio, for read-along preview and subtitle/timestamp export."), func() {
		sw := ui.Switch(usePtr(a, on), "").Key(keyPrefix + "-align-words").Label(i18n.T("Word-level timestamps")).Disabled(locked)
		if onChange != nil {
			sw.OnChange(onChange)
		}
	})
	if *on {
		a.alignerNeedRow(keyPrefix)
	}
}

// alignWordsRowCallback is alignWordsRow for state backed by an explicit setter
// (such as dub.Project settings saved through a.dubSettings).
func (a *app) alignWordsRowCallback(keyPrefix string, cur, locked bool, set func(bool)) {
	val := cur
	formRow(keyPrefix+"-align-words-row", i18n.T("Word-level timestamps"), i18n.T("Automatically align every word after generating audio, for read-along preview and subtitle/timestamp export."), func() {
		ui.Switch(localPtr(&val), "").Key(keyPrefix + "-align-words").Label(i18n.T("Word-level timestamps")).Disabled(locked).OnChange(func() {
			a.pullPtr(&val)
			if set != nil {
				set(val)
			}
		})
	})
	if cur {
		a.alignerNeedRow(keyPrefix)
	}
}

// alignerNeedRow displays a subtle warning with a Download button when the
// default forced aligner is known to be absent from disk.
func (a *app) alignerNeedRow(keyPrefix string) {
	e, ok := catalog.Builtin().ByID(catalog.DefaultAlign)
	if !ok {
		return
	}
	ready, known := a.modelOnDisk(e)
	if !known || ready {
		return
	}
	c := ui.Current()
	t := curTheme(c)
	m := a.model(e)
	dl := i18n.T("Download")
	if m.downloading {
		dl = i18n.T("Downloading…")
	}
	ui.Row().Key(keyPrefix+"-align-words-need").Style(mygostyle.Gap(px(t, sp2)), mygostyle.Align(mygostyle.Center)).Children(func() {
		caption(i18n.T("Needs %s", modelRef(e))).Style(mygostyle.TextColor(mygostyle.Palette.Warning), mygostyle.Grow(1), mygostyle.MinWidth(0))
		ghostIconButton(icons.DownloadMinimalistic, dl).Key(keyPrefix + "-align-download").Label(dl).Disabled(m.downloading).OnClick(func() {
			defer a.bump()
			a.download(e)
		})
	})
}

// openAlignOutput opens /align in file mode with audioPath and preloaded
// alignment output out so Stories, Audiobook, and Dubbing outputs can jump
// straight to live read-along preview and multi-format timestamp export.
func (a *app) openAlignOutput(audioPath, title, langCode string, out services.AlignOutput) {
	a.stopAlignPlayback()
	a.alSource = alignSourceFile
	a.alTakeID = ""
	a.alFile = audioPath
	a.alAudioPath = audioPath
	a.alText = out.Text
	a.alLang = langCode
	if a.alLang == "" {
		a.alLang = out.Language
	}
	if strings.TrimSpace(title) != "" {
		a.alTitle = strings.TrimSpace(title)
	} else if audioPath != "" {
		a.alTitle = strings.TrimSuffix(filepath.Base(audioPath), filepath.Ext(audioPath))
	}
	a.alErr, a.alNeed, a.alWordLimit = "", nil, alignWordPage
	cp := out
	if cp.Audio == "" {
		cp.Audio = audioPath
	}
	a.alResult = &cp
	a.alResultTake = ""
	a.alResultKey = "align:out:" + audioPath
	a.navigate("/align")
}

// saveRenderAlignment exports a finished longform render's word-level
// timestamps in format (srt, vtt, ass, lrc, json) and records the export.
func (a *app) saveRenderAlignment(r *lfRender, format string) {
	if r == nil || !services.RenderHasWords(r.body) {
		return
	}
	al := services.RenderAlignment(r.rec, r.body)
	ext := services.AlignExportExt(format)
	name := services.SafeFileName(r.rec.Title, "audiobook") + "." + ext
	rec, lib := r.rec, a.lib.svc.Library
	write := func(dst string) {
		if filepath.Ext(dst) == "" {
			dst += "." + ext
		}
		a.background(func() {
			data, err := services.ExportAlignment(al, format, rec.Title)
			if err == nil {
				err = os.WriteFile(dst, data, 0o644)
			}
			if err == nil && lib != nil {
				_, _ = lib.RecordExport(context.Background(), core.Export{
					Kind:      "timestamps",
					SourceID:  rec.ID,
					ProjectID: rec.ProjectID,
					Title:     rec.Title,
					Path:      dst,
					Format:    ext,
				})
			}
			a.post(func() {
				if err != nil {
					a.toastWarn(i18n.T("Export failed: %v", err))
				} else {
					a.toast(i18n.T("Saved %s", filepath.Base(dst)))
				}
			})
		})
	}
	if lfAlignExportDir != "" {
		write(filepath.Join(lfAlignExportDir, name))
		return
	}
	a.saveFile(mygo.SaveDialogOptions{
		Title:       i18n.T("Save as"),
		DefaultPath: name,
		Filters:     fileTypes(strings.ToUpper(ext), ext),
	}, write)
}

// lfAlignWarningText formats a non-fatal NoticeAlignSkipped warning on a
// longform render, returning "" when none exists.
func lfAlignWarningText(body services.RenderBody) string {
	var all []core.TakeNotice
	all = append(all, body.Warnings...)
	if body.Output != nil {
		all = append(all, body.Output.Warnings...)
	}
	for _, ch := range body.Chapters {
		all = append(all, ch.Warnings...)
	}
	for _, n := range all {
		if n.Code == services.NoticeAlignSkipped {
			return noticeText(n)
		}
	}
	return ""
}
