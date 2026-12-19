package main

// The Run panel: what stops the workflow from running, the run's
// controls (Run, Resume, Start a new run, Cancel), its progress item by
// item, and the results with Play, Show in Finder and Export all. Then
// the runs themselves (moved from workflow.go): the app's checks of a
// step, start, cancel, and stale results.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

// wfRunPanel builds the Run panel.
func (a *app) wfRunPanel() {
	c := ui.Current()
	t := curTheme(c)
	w := a.wf
	rep := a.wfReport()
	run := a.wfRun
	busy := a.wfBusy()
	k := tok(t)
	if a.wfErr != "" {
		ui.Column().Key("wf-run-err").Children(func() {
			banner(icons.DangerCircle, style.Palette.Danger, a.wfErr, func() {
				iconButton(icons.Close, i18n.T("Dismiss")).OnClick(func() {
					defer a.bump()
					a.wfErr = ""
				})
			})
		})
	}
	// What stops a run.
	if errs := rep.Errors(); errs > 0 {
		statusMark(icons.DangerCircle, style.Palette.Danger, i18n.N(errs, "%d problem to fix before running", "%d problems to fix before running", errs)).Style(style.FontWeight(600))
		for i, d := range rep.Diags {
			if d.Severity != workflow.Error {
				continue
			}
			label := d.Text()
			if n := w.Node(d.Node); n != nil {
				label = n.StepName(n.Kind.Label()) + ": " + label
			}
			node := d.Node
			row := ui.ButtonBase().Key(fmt.Sprintf("wf-run-diag-%d", i)).Label(label).Style(style.Padding(px(t, 3), px(t, 6)), style.Radius(px(t, radiusTag)), style.Gap(px(t, sp2)), style.Align(style.Center))
			row.Style(style.Hover(style.Background(k.Hover)))
			row.Children(func() {
				statusDot(style.Palette.Danger)
				ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.Grow(1), style.MinWidth(0))
			})
			if node != "" {
				row.OnClick(func() {
					a.wfSel, a.wfSelEdge, a.wfPanel = node, "", wfPanelStep
					a.bump()
				})
			}
		}
	} else if run == nil || a.wfStale() {
		ui.Text(i18n.N(rep.Items, "%d item to run", "%d items to run", rep.Items)).Style(style.FontWeight(600))
	}
	if a.wfStale() && !busy {
		banner(icons.InfoCircle, k.Text2, i18n.T("Settings changed since the last run. Running again makes only what changed."), nil)
	}
	// Controls.
	upToDate := run != nil && run.State == workflow.RunDone && !a.wfStale()
	ui.Row().Key("wf-run-buttons").Style(style.Gap(px(t, 6)), style.Wrap(true)).Children(func() {
		if busy {
			uiButton(i18n.T("Cancel")).Key("wf-run-cancel").OnClick(func() {
				defer a.bump()
				a.wfCancel()
			})
			return
		}
		if upToDate {
			// Every result is made: only a new run makes anything.
			uiButton(i18n.T("Start a new run")).Key("wf-run-again").
				Tooltip(i18n.T("Make every result again, even those that are up to date")).Disabled(rep.Errors() > 0).OnClick(func() {
				defer a.bump()
				a.wfStart(true)
			})
			return
		}
		label := i18n.T("Run workflow")
		switch {
		case a.wfResumable():
			label = i18n.T("Resume")
		case run != nil && run.State == workflow.RunFailed && !a.wfStale():
			label = i18n.T("Retry")
		}
		uiButton(label).Key("wf-run-go").Disabled(rep.Errors() > 0).OnClick(func() {
			defer a.bump()
			a.wfStart(false)
		})
		if run != nil && run.Signature != "" {
			ghostButton(i18n.T("Start a new run")).
				Tooltip(i18n.T("Make every result again, even those that are up to date")).Disabled(rep.Errors() > 0).OnClick(func() {
				defer a.bump()
				a.wfStart(true)
			})
		}
	})
	if run == nil || len(run.Items) == 0 {
		caption(i18n.T("Results show here as each item is made. A run you cancel, or that stops when AudioSmith quits, resumes where it stopped."))
		return
	}
	// Progress.
	done, failed, total := run.Counts()
	ui.Box().Style(style.Height(1), style.Background(k.Line))
	ui.Row().Style(style.Align(style.Center), style.Gap(px(t, sp2))).Children(func() {
		ui.Text(i18n.T("%d / %d items ready", done, total)).Style(style.FontWeight(600), style.Grow(1), style.MinWidth(0))
		caption(wfRunStateText(run, busy)).Style(style.SingleLine(true))
	})
	ui.ProgressBar(float64(done) / float64(max(total, 1))).Label(i18n.T("%d / %d items ready", done, total))
	a.liveRegion(func() {
		if j, ok := a.wfRunningJob(); ok {
			if n := w.Node(wfJobNode(j)); n != nil {
				msg := n.StepName(n.Kind.Label())
				if j.Progress.Message != "" {
					msg += " · " + j.Progress.Message
				}
				caption(msg)
			}
		}
	})
	if failed > 0 {
		ui.Text(i18n.N(failed, "%d item failed: fix it, then Retry.", "%d items failed: fix them, then Retry.", failed)).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Danger))
	}
	if run.Code != "" && !busy {
		ui.Text(wfErrorText(run.Code, run.Err)).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Danger))
	}
	outs := services.Outputs(w, run)
	if len(outs) > 0 {
		ui.Row().Children(func() {
			secondaryIconButton(icons.Export, i18n.T("Export all")).Label(i18n.T("Export all")).Tooltip(i18n.T("Copy every result into a folder")).OnClick(func() {
				defer a.bump()
				a.wfExportAll()
			})
		})
	}
	ui.Box().Style(style.Height(1), style.Background(k.Line))
	for i := range run.Items {
		a.wfItemRow(i, &run.Items[i], outs)
	}
}

// wfRunStateText says where a run is.
func wfRunStateText(r *workflow.Run, busy bool) string {
	switch {
	case busy:
		return i18n.T("Running")
	case r.State == workflow.RunDone:
		if !r.EndedAt.IsZero() && !r.StartedAt.IsZero() {
			return i18n.T("Done in %s", r.EndedAt.Sub(r.StartedAt).Round(time.Second).String())
		}
		return i18n.T("Done")
	case r.State == workflow.RunFailed:
		return i18n.T("Stopped")
	case r.State == workflow.RunCancelled:
		return i18n.T("Cancelled")
	case r.State == workflow.RunRunning:
		return i18n.T("Interrupted")
	}
	return ""
}

// wfRunningJob is the open workflow's running job, if any.
func (a *app) wfRunningJob() (jobs.Job, bool) {
	for _, j := range a.wfJobs {
		if j.State == jobs.StateRunning {
			return j, true
		}
	}
	return jobs.Job{}, false
}

// wfJobNode is the step a job works for.
func wfJobNode(j jobs.Job) string {
	var p struct {
		Node string `json:"node"`
	}
	json.Unmarshal(j.Params, &p)
	return p.Node
}

// wfItemRow is an item: its state and, open, its results.
func (a *app) wfItemRow(i int, it *workflow.RunItem, outs []services.WorkflowOutput) {
	c := ui.Current()
	t := curTheme(c)
	w := a.wf
	key := it.Key
	st := it.State()
	open := a.wfExpanded[key]
	k := tok(t)
	ui.Column().Key("wf-item-"+key).Style(style.Gap(px(t, sp1)), style.Padding(px(t, 2), 0)).Children(func() {
		head := ui.ButtonBase().Key("head").Label(it.Name).Style(style.Gap(px(t, sp2)), style.Align(style.Center), style.Padding(px(t, 4), px(t, 6)), style.Radius(px(t, radiusTag)))
		head.Style(style.Hover(style.Background(k.Hover)))
		head.Children(func() {
			ui.Column().Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				switch st {
				case workflow.StepDone:
					iconMark(icons.CheckCircle, style.Palette.Success, i18n.T("Made"))
				case workflow.StepFailed:
					iconMark(icons.CloseCircle, style.Palette.Danger, i18n.T("Failed"))
				case workflow.StepRunning:
					ui.Spinner().Style(style.Width(px(t, 12)), style.Height(px(t, 12))).Label(i18n.T("Running"))
				default:
					statusDot(k.G[5])
				}
			})
			ui.Textf("%02d", i+1).Style(style.Font(monoFont), style.FontSize(px(t, fsMicro)), style.TextColor(k.Text3))
			ui.Text(firstOf(it.Name, i18n.T("Item %d", i+1))).Style(style.FontSize(px(t, fsCaption)), style.SingleLine(true), style.Ellipsis("…"), style.Grow(1), style.MinWidth(0))
			if st == workflow.StepRunning {
				for _, id := range a.wfOrder() {
					if s := it.Steps[id]; s != nil && s.Status == workflow.StepRunning {
						if n := w.Node(id); n != nil {
							ui.Text(n.StepName(n.Kind.Label())).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.AccentInk), style.SingleLine(true))
						}
						break
					}
				}
			}
			ui.Icon(map[bool]icons.Icon{true: icons.AltArrowDown, false: icons.AltArrowRight}[open].Linear).Style(style.Width(px(t, 12)), style.Height(px(t, 12)), style.TextColor(k.Text3))
		})
		head.OnClick(func() {
			defer a.bump()
			a.wfExpanded[key] = !open
		})
		// Failures show at once.
		for _, id := range a.wfOrder() {
			s := it.Steps[id]
			n := w.Node(id)
			if s == nil || n == nil || s.Status != workflow.StepFailed {
				continue
			}
			ui.Text(n.StepName(n.Kind.Label())+": "+wfErrorText(s.Code, s.Err)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(style.Palette.Danger), style.MaxLines(3), style.Margin(0, 0, 0, px(t, 28)))
		}
		if !open && st != workflow.StepDone {
			return
		}
		for j, o := range outs {
			if o.Item != key {
				continue
			}
			a.wfOutputRow(j, o)
		}
		if open {
			for _, id := range a.wfOrder() {
				s := it.Steps[id]
				n := w.Node(id)
				if s == nil || n == nil {
					continue
				}
				for _, wcode := range s.Warnings {
					ui.Text(n.StepName(n.Kind.Label())+": "+wfWarningText(wcode)).Style(style.FontSize(px(t, fsMicro)), style.TextColor(style.Palette.Warning), style.Margin(0, 0, 0, px(t, 28)))
				}
				if s.Status == workflow.StepSkipped && s.Code == workflow.SkipBranch {
					ui.Text(i18n.T("%s: not on this item's branch", n.StepName(n.Kind.Label()))).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.Margin(0, 0, 0, px(t, 28)))
				}
			}
		}
	})
}

// wfOrder is the open workflow's steps in run order.
func (a *app) wfOrder() []string { return a.wfReport().Order }

// wfOutputRow is one result: what it is, Play or its text, Show in Finder.
func (a *app) wfOutputRow(j int, o services.WorkflowOutput) {
	c := ui.Current()
	t := curTheme(c)
	w := a.wf
	n := w.Node(o.Node)
	if n == nil {
		return
	}
	path := a.wfSvc.Path(w.ID, o.Value.File)
	ui.Column().Key(fmt.Sprintf("wf-out-%d", j)).Style(style.Gap(px(t, 2)), style.Padding(px(t, 4), px(t, 4), px(t, 4), px(t, 10)), style.Radius(px(t, radiusControl)), style.Background(tok(t).Subtle), style.Margin(0, 0, 0, px(t, 22))).Children(func() {
		ui.Row().Style(style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
			label := n.StepName(n.Kind.Label())
			switch o.Value.Type {
			case workflow.TypeAudio:
				label += " · " + lfClock(time.Duration(o.Value.Seconds*float64(time.Second)))
			default:
				label += " · " + i18n.N(o.Value.Chars, "%d character", "%d characters", o.Value.Chars)
			}
			ui.Text(label).Style(style.FontSize(px(t, fsMicro)), style.TextColor(tok(t).Text2), style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Ellipsis("…"))
			if o.Value.Type == workflow.TypeAudio {
				id := "wf:" + o.Item + ":" + o.Node
				tip, ic := i18n.T("Play"), icons.Play
				if a.pl.Playing(id) {
					tip, ic = i18n.T("Pause"), icons.Pause
				}
				iconButton(ic, tip).OnClick(func() {
					defer a.bump()
					src := path
					if strings.HasSuffix(strings.ToLower(path), ".m4a") {
						// The player reads WAV: play what was encoded.
						if in := a.wfExportInput(o); in != "" {
							src = in
						}
					}
					if err := a.pl.Toggle(id, src); err != nil {
						a.toastWarn(i18n.T("Can't play: %v", err))
					}
				})
			}
			if a.win != nil {
				p := path
				iconButton(icons.FolderOpen, i18n.T("Show in Finder")).OnClick(func() {
					defer a.bump()
					mygo.Shell.ShowItemInFolder(p)
				})
			}
		})
		if o.Value.Type != workflow.TypeAudio && o.Value.Text != "" {
			ui.Text(o.Value.Text).Style(style.FontSize(px(t, fsCaption)), style.MaxLines(4), style.Ellipsis("…")).Selectable()
		}
	})
}

// wfExportInput is the WAV an export step encoded, for playing.
func (a *app) wfExportInput(o services.WorkflowOutput) string {
	run := a.wfRun
	if run == nil {
		return ""
	}
	i := slices.IndexFunc(run.Items, func(it workflow.RunItem) bool { return it.Key == o.Item })
	if i < 0 {
		return ""
	}
	for _, e := range a.wf.Incoming(o.Node) {
		if s := run.Items[i].Steps[e.From]; s != nil && s.Out != nil && s.Out.Type == workflow.TypeAudio {
			return a.wfSvc.Path(a.wf.ID, s.Out.File)
		}
	}
	return ""
}

// --- checks -------------------------------------------------------------------------------

// wfReport is the open workflow's validation, kept until it changes.
func (a *app) wfReport() *workflow.Report {
	if a.wf == nil {
		return &workflow.Report{}
	}
	if a.wfRep == nil || a.wfRepVer != a.wfVer {
		a.wfRep, a.wfRepVer = workflow.Validate(a.wf, a.wfCheck), a.wfVer
	}
	return a.wfRep
}

// App-side diagnostics (workflow.Check).
const (
	wfCodeNotDownloaded = "app.not_downloaded"
	wfCodeVoice         = "app.voice"
	wfCodeTranslator    = "app.translator"
	wfCodeSTT           = "app.stt"
	wfCodeEncode        = "app.encode"
)

// wfCheck is what only the app knows about a step: its model downloaded,
// its voice there and usable, a translator and a speech-to-text model
// set up. It reads memory only (the models' state, the voices).
func (a *app) wfCheck(n *workflow.Node, _ workflow.Type) []workflow.Diagnostic {
	var out []workflow.Diagnostic
	add := func(sev workflow.Severity, code, msg string) {
		out = append(out, workflow.Diagnostic{Severity: sev, Code: code, Node: n.ID, Arg: msg})
	}
	stt := func() {
		m := dubModels(a.lib)
		if m.STT == "" {
			add(workflow.Error, wfCodeSTT, i18n.T("No speech-to-text model is available: download one in Settings → Models & network."))
			return
		}
		if e, ok := catalog.Builtin().ByRepo(m.STT); ok {
			if ready, known := a.modelOnDisk(e); known && !ready {
				add(workflow.Warning, wfCodeNotDownloaded, i18n.T("%s is not downloaded yet.", modelRef(e)))
			}
		}
	}
	switch n.Kind {
	case workflow.KindSpeak, workflow.KindConvert:
		if n.P.Model == "" {
			break
		}
		e := entryFor(n.P.Model)
		if ready, known := a.modelOnDisk(e); known && !ready {
			add(workflow.Warning, wfCodeNotDownloaded, i18n.T("%s is not downloaded yet.", modelRef(e)))
		}
		if e.NeedsReference && (n.P.Voice == "" || strings.Contains(n.P.Voice, ":")) {
			add(workflow.Error, wfCodeVoice, i18n.T("%s only clones voices: choose a saved cloned voice.", modelRef(e)))
		}
		if ref := n.P.Voice; ref != "" && !strings.Contains(ref, ":") {
			v := a.findVoice(ref)
			switch {
			case v == nil:
				add(workflow.Error, wfCodeVoice, i18n.T("Its voice was deleted: choose another."))
			default:
				if ok, why := voiceUsable(v, e); !ok {
					add(workflow.Error, wfCodeVoice, why)
				}
			}
		}
		if n.Kind == workflow.KindConvert {
			stt()
		}
	case workflow.KindTranscribe:
		stt()
	case workflow.KindTranslate:
		if ok, _ := a.dubTranslatorReady(dub.Settings{Translator: n.P.Translator}); !ok {
			add(workflow.Error, wfCodeTranslator, i18n.T("Translating needs a translation engine: a local model (Ollama, LM Studio) or a provider in Settings → Writing help."))
		}
	case workflow.KindExport:
		if n.P.Format == workflow.FormatM4A && !a.wfCanEncode() {
			add(workflow.Warning, wfCodeEncode, i18n.T("M4A needs the speech engine; it is not running."))
		}
	}
	return out
}

// wfCanEncode reports whether M4A can be written now.
func (a *app) wfCanEncode() bool {
	return a.wfEngine != nil || a.eng != nil && a.eng.sup != nil
}

// --- runs ---------------------------------------------------------------------------------

// wfStart runs the open workflow (again: every result anew).
func (a *app) wfStart(again bool) {
	defer a.bump()
	if a.wf == nil || a.wfBusy() {
		return
	}
	rep := a.wfReport()
	a.wfPanel = wfPanelRun
	if !rep.OK() {
		a.wfErr = i18n.T("Fix the steps marked in red first.")
		return
	}
	a.wfErr = ""
	w := a.wf.Clone()
	svc, sched := a.wfSvc, a.lib.sched
	a.background(func() {
		ctx := context.Background()
		// The working copy first: the run reads the saved one.
		_, err := svc.Save(ctx, w)
		var run *workflow.Run
		if err == nil {
			run, err = svc.Run(ctx, w.ID, services.RunOptions{Again: again, Priority: jobs.PriorityNormal})
		}
		var active []jobs.Job
		if err == nil && sched != nil {
			active, _ = svc.Active(ctx, w.ID)
		}
		a.post(func() {
			if a.wf == nil || a.wf.ID != w.ID {
				return
			}
			if err != nil {
				var inv *services.WorkflowInvalidError
				switch {
				case errors.As(err, &inv):
					a.wfErr = i18n.T("Fix the steps marked in red first.")
				case errors.Is(err, core.ErrBusy):
					a.wfErr = i18n.T("This workflow is running already.")
				default:
					a.wfErr = i18n.T("Could not start the run: %v", err)
				}
				return
			}
			// Events may have brought a later state of this run already.
			if a.wfRun == nil || a.wfRun.ID != run.ID {
				a.wfRun = run
			}
			for _, j := range active {
				if !j.State.Terminal() {
					a.wfJobs[j.ID] = j
				}
			}
			if len(run.Steps) == 0 {
				a.toast(i18n.T("Nothing changed since the last run: every result is ready."))
			}
		})
	})
}

// wfCancel stops the open workflow's run (it can resume later).
func (a *app) wfCancel() {
	if a.wf == nil {
		return
	}
	svc, id := a.wfSvc, a.wf.ID
	a.background(func() {
		if err := svc.Cancel(context.Background(), id); err != nil {
			a.post(func() { a.toastWarn(i18n.T("Could not stop the run: %v", err)) })
		}
	})
}

// wfStale reports whether the workflow changed since its last run.
func (a *app) wfStale() bool {
	if a.wf == nil || a.wfRun == nil || a.wfRun.Signature == "" {
		return false
	}
	rep := a.wfReport()
	if !rep.OK() {
		return false
	}
	items := a.wf.Items()
	return workflow.RunSignature(workflow.StepKeys(a.wf, rep, items, a.wfSalt()), items) != a.wfRun.Signature
}

// wfSalt is the service's salt (the speech-to-text model).
func (a *app) wfSalt() workflow.Salt {
	m := dubModels(a.lib)
	return func(n *workflow.Node) string {
		switch n.Kind {
		case workflow.KindTranscribe, workflow.KindConvert:
			return m.STT + "|" + m.Align
		}
		return ""
	}
}
