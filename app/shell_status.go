package main

// What goes on, which the window shows without a status bar (the ActNow
// family's window layout): the unfinished jobs of every owner (the
// scheduler's jobs.Updated, and the list at start), each cancellable by
// id, for the activity cards (shell_activity.go) and the Tasks page
// (shell_tasks.go); the downloads; the ⌘E quick switch, a dialog with the
// engine's state and models; and the notification centre, whose bell is
// at the sidebar's foot.

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/catalog"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/engine"
	"github.com/hehehai/AudioSmith/internal/engine/proto"
	"github.com/hehehai/AudioSmith/internal/hub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/oplog"
	"github.com/hehehai/AudioSmith/internal/services"
)

// downloads are the models downloading, catalogue first, in its order.
func (a *app) downloads() []*modelState {
	var out []*modelState
	entries := catalog.Builtin().Entries
	for i := range entries {
		if m := a.models[entries[i].ID]; m != nil && m.downloading {
			out = append(out, m)
		}
	}
	// Only downloading custom repositories need sorting. In particular,
	// an idle bell need not allocate keys for every installed model.
	var custom []string
	for k, m := range a.models {
		if m != nil && m.downloading && strings.HasPrefix(k, "repo:") {
			custom = append(custom, k)
		}
	}
	slices.Sort(custom)
	for _, k := range custom {
		out = append(out, a.models[k])
	}
	return out
}

// jobsChanged keeps the snapshot of unfinished jobs (every owner) the
// status bar lists; it runs on the main thread.
func (a *app) jobsChanged(j jobs.Job) {
	if prev, ok := a.jobList[j.ID]; ok && progressOnly(prev, j) {
		a.jobList[j.ID] = j // its progress: live parts (live.go), the caller's post
		if a.jobOrder != nil {
			if i, found := slices.BinarySearchFunc(a.jobOrder, j, compareJobs); found {
				a.jobOrder[i] = j
			} else {
				a.jobOrder = nil
			}
		}
		return
	}
	a.jobOrder = nil // a structural change also releases old job payloads
	defer a.bumpLater()
	defer a.updateTray() // the dot: red while a job generates
	if j.State.Terminal() || j.State == jobs.StateInterrupted {
		if _, ok := a.jobList[j.ID]; ok {
			a.jobEnded(j) // shell_activity.go: "done/total", the finished card
		}
		delete(a.jobList, j.ID)
		return
	}
	a.jobList[j.ID] = j
}

// activeJobs is a read-only view until the next update on the UI thread.
// Running jobs come first, then the oldest. Progress does not change order.
func (a *app) activeJobs() []jobs.Job {
	if len(a.jobOrder) != len(a.jobList) {
		a.jobOrder = make([]jobs.Job, 0, len(a.jobList))
		for _, j := range a.jobList {
			a.jobOrder = append(a.jobOrder, j)
		}
		slices.SortFunc(a.jobOrder, compareJobs)
	}
	return a.jobOrder
}

func compareJobs(x, y jobs.Job) int {
	if rx, ry := x.State == jobs.StateRunning, y.State == jobs.StateRunning; rx != ry {
		if rx {
			return -1
		}
		return 1
	}
	if c := x.Created.Compare(y.Created); c != 0 {
		return c
	}
	return strings.Compare(x.ID, y.ID)
}

// cancelJobByID cancels any job by its id, as the Studio's Cancel does for
// its own; a dub's job stops the dub, as its page's Cancel and its card's
// Stop do.
func (a *app) cancelJobByID(j jobs.Job) {
	if a.job != nil && a.job.id == j.ID {
		a.cancel()
		return
	}
	if strings.HasPrefix(j.Owner, services.DubOwner) && a.dubSvc != nil {
		a.stopActivity(j.Owner, []string{j.ID})
		return
	}
	for _, m := range a.models {
		if m.jobID == j.ID && m.downloading {
			a.cancelDownload(m.entry)
			return
		}
	}
	a.cancelJob(j.ID)
}

// quickSwitchDialog is ⌘E: a small dialog with the engine's state, the
// models in memory and the speech model to use, and what to do with them
// (the model shown nowhere else since the status bar went).
func (a *app) quickSwitchDialog() {
	c := ui.Current()
	dialogFrameDynamic("quick-switch", usePtr(a, &a.switchOpen), func() (string, string) {
		eng := a.engineSummary()
		state := map[engineState]string{engineStarting: i18n.T("Starting"), engineReady: i18n.T("Ready"), engineFailed: i18n.T("Stopped")}[eng.State]
		info := state
		if eng.Version != "" {
			info += " · " + i18n.T("version %s", eng.Version)
		}
		if eng.PID != 0 {
			info += " · PID " + itoa(eng.PID)
		}
		return i18n.T("Speech engine"), info
	}, func(t *ui.Theme) float32 { return px(t, 400) }, func() {
		t := curTheme(c)
		eng := a.engineSummary()
		k := tok(t)
		if eng.Err != "" {
			ui.Text(eng.Err).Style(s.FontSize(px(t, 12)), s.TextColor(s.Palette.Danger), s.MaxLines(3), s.Ellipsis("…"))
		}
		if mem := a.gpuMemory(); mem != "" {
			caption(mem)
		}
		sectionTitle(i18n.T("In memory"))
		if len(eng.Loaded) == 0 {
			ui.Text(i18n.T("No model loaded")).Style(s.FontSize(px(t, 12)))
		}
		for _, repo := range eng.Loaded {
			ui.Row().Key("loaded-"+repo).Style(s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
					ui.Text(catalog.Builtin().DisplayName(repo)).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
					if e, ok := catalog.Builtin().ByRepo(repo); ok {
						if short := modelShortLabel(e); short != "" {
							ui.Text(short).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
						}
					}
				})
				ghostButton(i18n.T("Unload")).Disabled(eng.Busy).OnClick(func() {
					defer a.bump()
					a.unload()
				})
			})
		}
		sectionTitle(i18n.T("Speech model"))
		ui.ScrollView().Key("switch-models").Style(s.MaxHeight(func() float32 { return max(c.Size().Get().Height*0.4, px(t, 120)) })).Children(func() {
			for _, e := range catalog.Builtin().ForTask(catalog.TaskTTS) {
				m := a.models[modelKey(e)]
				chosen := a.preset().Repo == e.Repo
				row := ui.ButtonBase().Key("switch-"+e.ID).Style(
					s.Padding(px(t, 5), px(t, sp2)),
					s.Radius(px(t, radiusControl)),
					s.Hover(s.Background(k.Hover)),
				).Label(e.DisplayName()).Tooltip(modelTip(e)).Checked(chosen)
				if chosen {
					row.Style(s.Background(k.Pressed), s.Hover(s.Background(k.Pressed)))
				}
				row.Children(func() {
					ui.Row().Style(s.Grow(1), s.Gap(px(t, 8)), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 1))).Children(func() {
							ui.Text(e.DisplayName()).Style(s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
							if short := modelShortLabel(e); short != "" {
								ui.Text(short).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0))
							}
						})
						if m != nil && m.known && m.local.State == hub.Downloaded {
							ui.Text(i18n.T("Downloaded")).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3), s.NoShrink(true))
						}
						if chosen {
							ui.Icon(icons.Check.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.AccentInk), s.NoShrink(true))
						}
					})
				})
				row.OnClick(func() {
					defer a.bump()
					a.selectModel(e)
				})
			}
		})
	}, func() {
		eng := a.engineSummary()
		uiButton(i18n.T("Preload")).Key("switch-preload").Disabled(eng.Busy || eng.State != engineReady || !needsMLXEngine(a.preset())).OnClick(func() {
			defer a.bump()
			a.preload()
		})
		iconButton(icons.Restart, i18n.T("Restart engine")).OnClick(func() {
			defer a.bump()
			a.restartEngine()
		})
		ui.Spacer()
		moreMenu("", func(m *ui.Menu) {
			m.Item(i18n.T("Unload")).Disabled(a.loadedModel == "" || a.job != nil).OnClick(func() {
				defer a.bump()
				a.unload()
			})
			m.Item(i18n.T("Clear cache")).Disabled(eng.State != engineReady).OnClick(func() {
				defer a.bump()
				a.flushEngine()
			})
			m.Item(i18n.T("Details")).OnClick(func() {
				defer a.bump()
				a.switchOpen = false
				a.navigate("/engine")
			})
		})
	})
}

// gpuMemory describes the gpu worker's memory, from its last stats.
func (a *app) gpuMemory() string {
	for _, w := range a.workers {
		if w.Role == proto.RoleGPU && w.Stats != nil && w.State == engine.WorkerReady {
			return i18n.T("Memory: %s in use · %s cached", catalog.HumanSize(w.Stats.Memory.Active), catalog.HumanSize(w.Stats.Memory.Cache))
		}
	}
	return ""
}

// noticePosted adds a notification to the centre's snapshot and shows it
// as a toast.
func (a *app) noticePosted(n core.Notification) {
	for i := range a.notices {
		if a.notices[i].ID == n.ID {
			a.notices = append(a.notices[:i], a.notices[i+1:]...)
			break
		}
	}
	a.notices = append([]core.Notification{n}, a.notices...)
	msg := n.Title
	if n.Body != "" {
		msg += ": " + n.Body
	}
	a.toast(msg)
}

// notify posts a notification (on any goroutine).
func (a *app) notify(sev core.Severity, title, body, link string) {
	a.notes.Post(core.Notification{Severity: sev, Title: title, Body: body, Link: link})
}

// noticeCentreIn lists the notifications, newest first, under their
// heading (Mark all read, Clear): the bell's popover (shell_bell.go),
// at most maxH tall.
func (a *app) noticeCentreIn(maxH func() float32) {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Style(s.Gap(px(t, sp2)), s.Padding(0, px(t, 4)), s.MinHeight(0), s.Shrink(1)).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			sectionHeading(i18n.T("Notifications")).Style(s.Grow(1))
			ghostButton(i18n.T("Mark all read")).Disabled(len(a.notices) == 0).OnClick(func() {
				defer a.bump()
				for i := range a.notices {
					a.notices[i].Read = true
				}
				notes := a.notes
				a.async(func() { oplog.Err("notifications.read", notes.MarkRead(context.Background(), "")) })
			})
			ghostButton(i18n.T("Clear")).Disabled(len(a.notices) == 0).OnClick(func() {
				defer a.bump()
				a.notices = nil
				notes := a.notes
				a.async(func() { oplog.Err("notifications.clear", notes.Clear(context.Background())) })
			})
		})
		if len(a.notices) == 0 {
			ui.Text(i18n.T("Nothing new.")).Style(s.TextColor(s.Palette.TextMuted), s.Padding(px(t, 8), 0))
			return
		}
		ui.ScrollView().Style(s.MaxHeight(maxH), s.MinHeight(0), s.Shrink(1)).Children(func() {
			ui.Column().Style(s.Gap(px(t, 6))).Children(func() {
				for _, n := range a.notices {
					a.noticeRow(n)
				}
			})
		})
	})
}

func (a *app) noticeRow(n core.Notification) {
	c := ui.Current()
	t := curTheme(c)
	color := s.Palette.TextMuted
	switch n.Severity {
	case core.SeverityError:
		color = s.Palette.Danger
	case core.SeverityWarning:
		color = s.Palette.Warning
	case core.SeveritySuccess:
		color = s.Palette.Success
	}
	k := tok(t)
	row := ui.Row().Key("notice-"+n.ID).Style(s.Gap(px(t, sp2)), s.Padding(px(t, sp2)), s.Radius(px(t, radiusControl)), s.Align(s.Start))
	if !n.Read {
		row.Style(s.Background(k.Subtle))
	}
	row.Children(func() {
		ui.Box().Style(s.Width(px(t, 6)), s.Height(px(t, 6)), s.Radius(px(t, 3)), s.Background(color), s.Margin(px(t, 6), 0, 0, 0))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
			ui.Text(n.Title).Style(s.FontSize(px(t, fsBody)), s.FontWeight(600), s.MaxLines(2), s.Ellipsis("…"))
			if n.Body != "" {
				ui.Text(n.Body).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2), s.MaxLines(4), s.Ellipsis("…")).Selectable()
			}
			ui.Text(timeAgo(n.Time)).Style(s.FontSize(px(t, fsMicro)), s.TextColor(k.Text3))
		})
		if n.Link != "" {
			ghostButton(i18n.T("Open")).OnClick(func() {
				defer a.bump()
				a.noticesOpen = false
				a.openURL(n.Link)
			})
		}
	})
}

// timeAgo says how long ago t was, briefly.
func timeAgo(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return i18n.T("just now")
	case d < time.Hour:
		return i18n.N(int(d.Minutes()), "%d minute ago", "%d minutes ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.N(int(d.Hours()), "%d hour ago", "%d hours ago", int(d.Hours()))
	}
	return i18n.DateTime(t)
}
