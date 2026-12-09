package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/engine"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// engineSettingsSection is Settings → Engine (the Engine page before 0.5
// F1): Restart and ⋯ (the log, the model cache), the engine's processes,
// and its files.
func (a *app) engineSettingsSection() {
	c := ui.Current()
	t := c.Theme()
	stopped := a.engState == engineFailed
	for _, w := range a.workers {
		stopped = stopped || w.State == engine.WorkerFailed
	}
	ui.Row().Key("engine-actions").Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
		caption(i18n.T("AudioSmith runs speech models in audiosmith-engine, a helper built on mlx-audio-swift that runs on the Mac's GPU with MLX. It loads them, without the network, from the model folder Settings → Models & network downloads into (the Hugging Face cache the Python tools share).")).Style(s.Wrap(true), s.Grow(1), s.MinWidth(0))
		restart := ghostIconButton
		if stopped {
			restart = primaryIconButton // the one thing to do now
		}
		restart(icons.Restart, i18n.T("Restart engine")).Key("restart").Label(i18n.T("Restart engine")).Style(s.Shrink(0)).OnClick(func() {
			defer a.bump()
			a.restartEngine()
		})
		moreMenu("", func(m *ui.Menu) {
			m.Item(i18n.T("Open log")).Disabled(a.logPath == "").OnClick(func() {
				defer a.bump()
				mygo.Shell.OpenPath(a.logPath)
			})
			m.Item(i18n.T("Open model cache")).OnClick(func() {
				defer a.bump()
				dir := modelCache(a.prefs)
				os.MkdirAll(dir, 0o755)
				mygo.Shell.OpenPath(dir)
			})
		})
	})
	sectionTitle(i18n.T("Processes"))
	workers := a.workers
	if len(workers) == 0 {
		workers = []engine.WorkerStatus{{Role: proto.RoleGPU, State: engine.WorkerStarting}}
	}
	for _, w := range workers {
		a.workerCard(w)
	}
	sectionTitle(i18n.T("Files"))
	card().Children(func() {
		infoGrid([][2]string{
			{i18n.T("Engine"), orDash(a.eng.Path())},
			{i18n.T("Takes"), a.takeStore.AudioDir()},
			{i18n.T("Model cache"), modelCache(a.prefs)},
			{i18n.T("Log"), orDash(a.logPath)},
		})
	})
}

// workerCard shows one engine process: its state, models, memory and jobs,
// and why it stopped.
func (a *app) workerCard(w engine.WorkerStatus) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	fillCard().Children(func() {
		color, state := s.Palette.Warning, i18n.T("Starting")
		switch w.State {
		case engine.WorkerReady:
			color, state = s.Palette.Success, i18n.T("Ready")
		case engine.WorkerFailed:
			color, state = s.Palette.Danger, i18n.T("Stopped")
		case engine.WorkerStopped:
			// Not started yet (the listen and media workers start when
			// first needed), or stopped while quitting.
			color, state = k.G[5], i18n.T("Not running: starts when needed")
		}
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			statusDot(color)
			ui.Text(roleTitle(w.Role)).Style(s.FontWeight(600), s.SingleLine(true))
			caption(state).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
		})
		var rows [][2]string
		if w.Hello != nil {
			rows = append(rows, [2]string{i18n.T("Version"), w.Hello.Version})
			if d := w.Hello.Device; d.Name != "" {
				rows = append(rows, [2]string{i18n.T("Device"), fmt.Sprintf("%s · %s · %s", d.Name, catalog.HumanSize(d.Memory), d.OS)})
			}
		}
		if w.PID != 0 {
			rows = append(rows, [2]string{i18n.T("Process"), fmt.Sprint(w.PID)})
		}
		var models []string
		if w.Stats != nil {
			for _, m := range w.Stats.Models {
				name := catalog.Builtin().DisplayName(m.Model)
				if m.Bytes > 0 {
					name += " · " + catalog.HumanSize(m.Bytes)
				}
				models = append(models, name)
			}
			rows = append(rows, [2]string{i18n.T("Memory"), i18n.T("%s in use · %s at most",
				catalog.HumanSize(w.Stats.Memory.Active), catalog.HumanSize(w.Stats.Memory.Peak))})
		}
		if w.Stats == nil && w.Role == proto.RoleGPU {
			for _, m := range a.engineSummary().Loaded {
				models = append(models, catalog.Builtin().DisplayName(m))
			}
		}
		if w.State == engine.WorkerReady {
			loaded := i18n.T("No model loaded")
			if len(models) > 0 {
				loaded = strings.Join(models, "\n")
			}
			rows = append(rows, [2]string{i18n.T("Loaded models"), loaded})
		}
		if len(w.Running) > 0 {
			rows = append(rows, [2]string{i18n.T("Jobs"), strings.Join(w.Running, "\n")})
		}
		if w.Restarts > 0 {
			rows = append(rows, [2]string{i18n.T("Restarts"), fmt.Sprint(w.Restarts)})
		}
		if len(rows) > 0 {
			infoGrid(rows)
		}
		if msg := failureText(w); msg != "" {
			ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Start)).Children(func() {
				ui.Icon(icons.DangerCircle.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(s.Palette.Danger), s.NoShrink(true))
				ui.Text(msg).Style(s.FontSize(px(t, fsCaption)), s.TextColor(s.Palette.Danger), s.Grow(1), s.MinWidth(0)).Selectable()
				a.reportLink(failure{key: string(w.Role) + "@" + w.Since.UTC().Format(time.RFC3339Nano), title: i18n.T("The engine stopped"),
					code: codeEngine, kind: "engine_" + string(w.Reason), where: "Engine › " + string(w.Role), message: w.Err, atError: true})
			})
		}
		if w.StderrTail != "" && w.State == engine.WorkerFailed {
			ui.Text(w.StderrTail).Style(s.Font(monoFont), s.FontSize(px(t, fsMicro)), s.Padding(px(t, sp3)), s.Radius(px(t, radiusControl)), s.Background(k.Bg)).Selectable()
		}
	})
}

func infoGrid(rows [][2]string) {
	c := ui.Current()
	t := curTheme(c)
	ui.Box().Style(s.Columns(s.Tracks(s.Fixed(px(t, 120)), s.Fr(1))), s.GapX(px(t, sp3)), s.GapY(px(t, 6))).Children(func() {
		for _, r := range rows {
			ui.Text(r[0]).Style(s.FontSize(px(t, fsCaption)), s.TextColor(tok(t).Text2))
			ui.Text(r[1]).Style(s.FontSize(px(t, fsCaption)), s.MinWidth(0)).Selectable()
		}
	})
}

// roleTitle names an engine process for people.
func roleTitle(r proto.Role) string {
	switch r {
	case proto.RoleListen:
		return i18n.T("Microphone engine")
	case proto.RoleMedia:
		return i18n.T("Media engine")
	}
	return i18n.T("Speech engine")
}
