package main

// Forced alignment workbench (/align): align an existing speech take or an
// imported audio/video file against a transcript for word-level timestamps,
// live read-along highlight playback, and multi-format export (JSON, SRT,
// VTT, ASS, LRC, Markdown).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/lang"
	"github.com/hehehai/AudioSmith/internal/services"
)

var (
	alignIcon        = icons.ClockCircle
	alignExportDir   string // test seam for saveFileOr (no save panel)
	alignAudioExts   = []string{"wav", "mp3", "m4a", "flac", "ogg", "opus", "mp4", "mov"}
	alignTextExts    = []string{"txt", "md"}
	alignExportOrder = []string{
		services.AlignFormatJSON, services.AlignFormatSRT, services.AlignFormatVTT,
		services.AlignFormatASS, services.AlignFormatLRC, services.AlignFormatMD,
	}
)

const (
	alignSourceTake   = 0
	alignSourceFile   = 1
	alignViewFollow   = 0
	alignViewTimeline = 1
	alignWordPage     = 400
	alignTextMaxBytes = 2 << 20
)

type alignJob struct {
	id, owner, takeID, stage string
	fraction                 float64
	started                  time.Time
	cancelling               bool
}

// alignState is the Time alignment workbench's view state.
type alignState struct {
	alSource                   int
	alTakeID, alFile, alText   string
	alLang, alLangQ            string
	alLangOpen                 bool
	alJob                      *alignJob
	alErr                      string
	alNeed                     *catalog.Entry
	alResult                   *services.AlignOutput
	alResultTake, alAudioPath  string
	alResultKey, alTitle       string
	alViewMode, alWordLimit    int
	alExportFmt, alExportLabel string
	alExportLocale             string
	alPeaks                    map[string][]float32
	alPeaksPending             map[string]bool
	alPeaksOrder               []string
	alScrubbing                bool
	alScrubFrac                float32
	alPosRev                   *ui.Signal[int]
}

func (a *app) openAlign(lib *library) {
	a.alExportFmt = services.AlignFormatJSON
	a.alWordLimit = alignWordPage
	core.On(lib.bus, func(u jobs.Updated) {
		if u.Chunk == nil && strings.HasPrefix(u.Job.Owner, services.AlignOwner) {
			a.postJob(u.Job, func() { a.alignJobUpdated(u.Job) })
		}
	})
}

func (a *app) alignBadge() string {
	if a.alJob == nil {
		return ""
	}
	if a.alJob.fraction >= 0 {
		return fmt.Sprintf("%.0f%%", a.alJob.fraction*100)
	}
	return "…"
}

func (a *app) alignerEntry() catalog.Entry {
	if e, ok := catalog.Builtin().ByID(catalog.DefaultAlign); ok {
		return e
	}
	return entryFor(services.DefaultAlignerRepo)
}

// alignTakes lists speech takes and vocal/aligned music takes, newest first.
func (a *app) alignTakes() []*core.Take {
	var out []*core.Take
	seenSel := false
	for i := range a.takes {
		t := &a.takes[i]
		isMusic := t.Origin == core.TakeMusic || t.Music != nil
		if !isMusic || t.HasWords() || (t.Music != nil && !t.Music.Instrumental && strings.TrimSpace(t.Music.Lyrics) != "") || t.ID == a.alTakeID {
			out = append(out, t)
			if t.ID == a.alTakeID {
				seenSel = true
			}
		}
	}
	if !seenSel && a.alTakeID != "" && a.takePages.align.ID == a.alTakeID {
		out = append(out, &a.takePages.align)
	}
	return out
}

// openAlignForTake navigates to /align, selects t, pre-fills its audio,
// language and text, and loads its existing word timestamps when present.
func (a *app) openAlignForTake(t *core.Take) {
	if t == nil {
		a.navigate("/align")
		return
	}
	a.alSource = alignSourceTake
	a.selectAlignTake(t)
	a.navigate("/align")
}

func (a *app) selectAlignTake(t *core.Take) {
	a.stopAlignPlayback()
	a.alSource, a.alFile = alignSourceTake, ""
	a.alErr, a.alNeed, a.alWordLimit = "", nil, alignWordPage
	if t == nil {
		a.alTakeID, a.alAudioPath, a.alResult, a.alResultTake, a.alResultKey = "", "", nil, "", ""
		a.takePages.align = core.Take{}
		return
	}
	a.alTakeID, a.alAudioPath = t.ID, a.takeStore.AudioPath(*t)
	a.takePages.align = *t
	a.alText, a.alLang = t.Text, alignLangFromTake(t)
	if t.Music != nil && strings.TrimSpace(t.Music.Lyrics) != "" {
		a.alText = services.StripMusicLyricsTags(t.Music.Lyrics)
	}
	a.alTitle = strings.TrimSuffix(exportName(t), ".wav")
	if t.HasWords() {
		out := services.TakeAlignment(*t, 0, 0)
		a.alResult, a.alResultTake, a.alResultKey = &out, t.ID, "align:take:"+t.ID
	} else {
		a.alResult, a.alResultTake, a.alResultKey = nil, "", ""
	}
}

func (a *app) selectAlignFile(path string) {
	if strings.TrimSpace(path) == "" {
		a.clearAlignFile()
		return
	}
	a.stopAlignPlayback()
	a.alSource, a.alFile, a.alAudioPath = alignSourceFile, path, path
	a.alTitle = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	a.alErr, a.alNeed, a.alWordLimit = "", nil, alignWordPage
	a.alResult, a.alResultTake, a.alResultKey = nil, "", ""
}

// clearAlignFile leaves imported-file mode and returns to generated-take
// selection, restoring the previously selected take when still present.
func (a *app) clearAlignFile() {
	a.stopAlignPlayback()
	a.alSource, a.alFile = alignSourceTake, ""
	a.alErr, a.alNeed, a.alWordLimit = "", nil, alignWordPage
	if tk := a.findTake(a.alTakeID); tk != nil {
		a.selectAlignTake(tk)
		return
	}
	a.alTakeID, a.alAudioPath = "", ""
	a.alResult, a.alResultTake, a.alResultKey = nil, "", ""
}

func alignLangFromTake(t *core.Take) string {
	raw := strings.TrimSpace(t.Language)
	if raw == "" || strings.EqualFold(raw, "auto") {
		return ""
	}
	if e, ok := catalog.Builtin().ByRepo(t.Model); ok {
		for _, l := range e.Languages {
			if strings.EqualFold(l.Value, raw) || strings.EqualFold(l.Code, raw) {
				return l.Code
			}
		}
	}
	if l, ok := lang.Lookup(raw); ok {
		return l.Code
	}
	if ms := lang.Search(raw); len(ms) > 0 && strings.EqualFold(ms[0].Name, raw) {
		return ms[0].Code
	}
	return ""
}

func alignFileOK(path string, exts []string) bool {
	return slices.Contains(exts, strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."))
}

func (a *app) alignDropped(paths []string) {
	for _, p := range paths {
		if alignFileOK(p, alignAudioExts) {
			a.selectAlignFile(p)
			return
		}
	}
	for _, p := range paths {
		if alignFileOK(p, alignTextExts) {
			a.loadAlignTextFile(p)
			return
		}
	}
	a.toast(i18n.T("Drop an audio or video file."))
}

func (a *app) chooseAlignAudio() {
	a.openFile(mygo.OpenDialogOptions{
		Title:   i18n.T("Choose audio or video"),
		Filters: fileTypes(i18n.T("Audio or video"), alignAudioExts...),
	}, a.selectAlignFile)
}

func (a *app) chooseAlignText() {
	a.openFile(mygo.OpenDialogOptions{
		Title:   i18n.T("Import text"),
		Filters: fileTypes(i18n.T("Text"), alignTextExts...),
	}, a.loadAlignTextFile)
}

func (a *app) loadAlignTextFile(path string) {
	a.background(func() {
		f, err := os.Open(path)
		if err != nil {
			a.post(func() { a.toastWarn(i18n.T("Could not read the file: %v", err)) })
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, alignTextMaxBytes))
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not read the file: %v", err))
				return
			}
			a.alText = strings.TrimSpace(string(data))
		})
	})
}

func (a *app) canStartAlign() bool {
	if a.alJob != nil || strings.TrimSpace(a.alText) == "" {
		return false
	}
	if a.alSource == alignSourceTake {
		return a.findTake(a.alTakeID) != nil
	}
	return strings.TrimSpace(a.alFile) != ""
}

// startAlign submits an asynchronous forced-alignment job.
func (a *app) startAlign() {
	if a.alJob != nil {
		a.toast(i18n.T("An alignment is already running."))
		return
	}
	if a.lib == nil || a.lib.svc == nil || a.lib.svc.Align == nil {
		return
	}
	txt := strings.TrimSpace(a.alText)
	if txt == "" {
		return
	}
	req := services.AlignRequest{ID: core.NewID(time.Now()), Text: txt, Language: a.alLang}
	if a.alSource == alignSourceTake {
		tk := a.findTake(a.alTakeID)
		if tk == nil {
			return
		}
		req.Audio, req.TakeID, req.SaveToTake = a.takeStore.AudioPath(*tk), tk.ID, true
		if tk.Render != nil && len(tk.Render.Chunks) > 0 {
			req.Chunks = tk.Render.Chunks
		}
		a.alTitle = strings.TrimSuffix(exportName(tk), ".wav")
	} else {
		if strings.TrimSpace(a.alFile) == "" {
			return
		}
		req.Audio = a.alFile
		a.alTitle = strings.TrimSuffix(filepath.Base(a.alFile), filepath.Ext(a.alFile))
	}
	a.alErr, a.alNeed = "", nil
	owner := services.AlignOwner + req.ID
	a.alJob = &alignJob{owner: owner, takeID: req.TakeID, stage: i18n.T("Starting…"), fraction: -1, started: time.Now()}
	svc := a.lib.svc.Align
	a.async(func() {
		_, id, err := svc.Submit(context.Background(), req)
		a.post(func() {
			j := a.alJob
			if j == nil || j.owner != owner {
				return
			}
			if err != nil {
				a.alJob = nil
				a.alignRefused(err)
				return
			}
			if j.id == "" {
				j.id = id
			}
			if j.cancelling {
				a.cancelJob(id)
			}
		})
	})
}

func (a *app) alignRefused(err error) {
	var lic *core.LicenceRequiredError
	switch {
	case errors.As(err, &lic):
		a.askLicence(entryFor(lic.Model), a.startAlign)
	case errors.Is(err, core.ErrNotDownloaded):
		e := a.alignerEntry()
		a.alNeed, a.alErr = &e, i18n.T("%s is not downloaded yet.", modelRef(e))
	default:
		a.alErr = err.Error()
	}
}

func (a *app) cancelAlign() {
	j := a.alJob
	if j == nil {
		return
	}
	j.cancelling, j.stage = true, i18n.T("Cancelling…")
	if j.id != "" {
		a.cancelJob(j.id)
	}
}

func (a *app) alignJobUpdated(u jobs.Job) {
	j := a.alJob
	if j == nil || u.Owner != j.owner {
		return
	}
	j.id = u.ID
	switch u.State {
	case jobs.StateWaiting, jobs.StateQueued:
		if !j.cancelling {
			j.stage = i18n.T("Waiting for the engine…")
		}
	case jobs.StateRunning:
		if !j.cancelling && u.Progress.Stage != "" {
			j.stage = stageText(u.Progress.Stage)
		}
		j.fraction = u.Progress.Fraction
	case jobs.StateSucceeded:
		takeID := j.takeID
		a.alJob = nil
		var out services.AlignOutput
		if err := json.Unmarshal(u.Result, &out); err != nil {
			a.alErr = err.Error()
			return
		}
		a.stopAlignPlayback()
		a.alResult, a.alResultTake, a.alResultKey, a.alWordLimit = &out, takeID, "align:"+u.ID, alignWordPage
		switch {
		case takeID != "":
			if tk := a.findTake(takeID); tk != nil {
				a.alAudioPath = a.takeStore.AudioPath(*tk)
			}
		case a.alSource == alignSourceFile && a.alFile != "":
			a.alAudioPath = a.alFile
		default:
			a.alAudioPath = out.Audio
		}
		a.toast(i18n.T("Alignment complete"))
	case jobs.StateFailed:
		a.alJob, a.alErr = nil, jobErrorText(u.Err)
	case jobs.StateCancelled:
		a.alJob = nil
		a.toast(i18n.T("Alignment cancelled"))
	}
}

// ---- Playback ----

func (a *app) alignPlayID() string {
	if a.alResultKey != "" {
		return a.alResultKey
	}
	return "align:current"
}

func (a *app) alignDuration() float64 {
	if a.alResult != nil {
		if a.alResult.Duration > 0 {
			return a.alResult.Duration
		}
		if n := len(a.alResult.Words); n > 0 {
			return a.alResult.Words[n-1].End
		}
		if n := len(a.alResult.Segments); n > 0 {
			return a.alResult.Segments[n-1].End
		}
	}
	if d := a.pl.Duration().Seconds(); d > 0 {
		return d
	}
	return 0
}

func (a *app) alignPosition() float64 {
	if a.alScrubbing {
		if dur := a.alignDuration(); dur > 0 {
			return float64(a.alScrubFrac) * dur
		}
		return 0
	}
	id := a.alignPlayID()
	if a.pl.Current() != id {
		return -1
	}
	if dur := a.alignDuration(); dur > 0 {
		return float64(a.pl.Progress(id)) * dur
	}
	return 0
}

func (a *app) alignTogglePlay() {
	if a.alAudioPath == "" {
		return
	}
	a.alScrubbing = false
	if err := a.pl.Toggle(a.alignPlayID(), a.alAudioPath); err != nil {
		a.toastWarn(i18n.T("Cannot play: %v", err))
	}
}

func (a *app) alignSeek(sec float64) {
	if a.alAudioPath == "" {
		return
	}
	a.alScrubbing = false
	dur, id := a.alignDuration(), a.alignPlayID()
	if err := a.pl.Play(id, a.alAudioPath); err != nil {
		a.toastWarn(i18n.T("Cannot play: %v", err))
		return
	}
	if dur > 0 {
		a.pl.Seek(id, float32(min(max(sec/dur, 0), 1)))
	}
}

func (a *app) stopAlignPlayback() {
	a.alScrubbing = false
	if strings.HasPrefix(a.pl.Current(), "align:") {
		a.pl.Stop()
	}
}

// activeWordIndex returns the index of the word spoken at pos seconds, or -1.
func activeWordIndex(words []core.Word, pos float64) int {
	if pos < 0 {
		return -1
	}
	for i, w := range words {
		if pos >= w.Start && (pos < w.End || (w.End <= w.Start && pos == w.Start)) {
			return i
		}
	}
	return -1
}

// formatAlignTime formats seconds as "mm:ss.cc" (e.g. "00:03.42").
func formatAlignTime(sec float64) string {
	cs := int(max(sec, 0)*100 + 0.5)
	return fmt.Sprintf("%02d:%02d.%02d", cs/6000, (cs/100)%60, cs%100)
}

func formatAlignRange(start, end float64) string {
	return formatAlignTime(start) + " – " + formatAlignTime(end)
}

// ---- Export & Copy ----

func alignFormatLabel(format string) string {
	switch format {
	case services.AlignFormatJSON:
		return i18n.T("JSON (word timestamps)")
	case services.AlignFormatSRT:
		return i18n.T("SRT subtitles")
	case services.AlignFormatVTT:
		return i18n.T("VTT subtitles")
	case services.AlignFormatASS:
		return i18n.T("ASS subtitles")
	case services.AlignFormatLRC:
		return i18n.T("LRC timeline")
	case services.AlignFormatMD:
		return i18n.T("Markdown (with timestamps)")
	}
	return format
}

func alignFormatLabels() []string {
	out := make([]string, len(alignExportOrder))
	for i, f := range alignExportOrder {
		out[i] = alignFormatLabel(f)
	}
	return out
}

func alignFormatKey(label string) string {
	for _, f := range alignExportOrder {
		if alignFormatLabel(f) == label {
			return f
		}
	}
	return services.AlignFormatJSON
}

func (a *app) syncAlignExportLabel() {
	if a.alExportFmt == "" {
		a.alExportFmt = services.AlignFormatJSON
	}
	if loc := i18n.Locale(); a.alExportLabel == "" || a.alExportLocale != loc {
		a.alExportLabel, a.alExportLocale = alignFormatLabel(a.alExportFmt), loc
	}
}

func (a *app) setAlignExportFormat(format string) {
	a.alExportFmt, a.alExportLabel, a.alExportLocale = format, alignFormatLabel(format), i18n.Locale()
}

func (a *app) currentAlignFormat() string {
	a.syncAlignExportLabel()
	return alignFormatKey(a.alExportLabel)
}

func (a *app) alignExportFileName(format string) string {
	base := strings.TrimSpace(a.alTitle)
	if base == "" {
		base = "alignment"
	}
	return safeName(base) + "." + services.AlignExportExt(format)
}

func (a *app) exportAlignFile() {
	if a.alResult == nil {
		return
	}
	format := a.currentAlignFormat()
	data, err := services.ExportAlignment(*a.alResult, format, a.alTitle)
	if err != nil {
		a.toastWarn(i18n.T("Export failed: %v", err))
		return
	}
	ext := services.AlignExportExt(format)
	o := mygo.SaveDialogOptions{
		Title:       i18n.T("Export file"),
		DefaultPath: a.alignExportFileName(format),
		Filters:     fileTypes(strings.ToUpper(ext), ext),
	}
	a.saveFileOr(alignExportDir, o, func(dst string) {
		dst = ensureExt(dst, ext)
		a.writeInBackground(dst, func(dst string) error { return os.WriteFile(dst, data, 0o644) })
	})
}

func (a *app) copyAlignOutput() {
	if a.alResult == nil {
		return
	}
	data, err := services.ExportAlignment(*a.alResult, a.currentAlignFormat(), a.alTitle)
	if err != nil {
		a.toastWarn(i18n.T("Export failed: %v", err))
		return
	}
	mygoClipboard(strings.TrimRight(string(data), "\n"))
	a.toast(i18n.T("Copied to the clipboard"))
}
