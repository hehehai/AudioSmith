package main

// The Tasks page (/tasks): the activity cards in full (the ActNow family's
// window spec §2.4). What goes on now — a stopped engine, dictation, calls,
// the work of each project, downloads — then every job that runs or
// waits, with its stage, how far it is and Cancel. The sidebar does not
// list it: the cards' "View all", the rail's count and the palette open it.

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

func (a *app) tasksPage() {
	c := ui.Current()
	t := c.Theme()
	active := a.activeJobs()
	note := ""
	if n := len(active); n > 0 {
		note = i18n.N(n, "%d job", "%d jobs", n)
	}
	pageHeaderBar(pageHead{title: i18n.T("Tasks"), count: note})
	scrollView(a, "tasks-main").Style(s.Grow(1)).Children(func() {
		ui.Column().Style(s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t)), s.Gap(px(t, sp5))).Children(func() {
			caption(i18n.T("What AudioSmith is doing: renders, dubs, takes, exports and downloads go on in the background, a few at a time.")).Style(s.Wrap(true))
			if len(a.actCards) == 0 && len(active) == 0 {
				emptyState(tasksIcon, i18n.T("Nothing is running."), i18n.T("Renders, dubs, exports and downloads show here while they run."), nil)
				return
			}
			if len(a.actCards) > 0 {
				settingGroup(i18n.N(len(a.actCards), "Going on · %d", "Going on · %d", len(a.actCards)), func() {
					for _, cd := range a.actCards {
						a.taskCardRow(cd)
					}
				})
			}
			if len(active) == 0 {
				return
			}
			settingGroup(i18n.N(len(active), "Running and waiting · %d", "Running and waiting · %d", len(active)), func() {
				for _, j := range active {
					a.taskJobRow(j)
				}
			})
		})
	})
}

// taskCardRow is an activity card as a row of the Tasks page: a click on
// it goes where it is managed, its button stops it.
func (a *app) taskCardRow(cd actCard) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	settingBlock("card-"+cd.key, func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			b := ui.ButtonBase().Key("open").Style(
				s.Grow(1),
				s.MinWidth(0),
				s.Gap(px(t, sp2)),
				s.Align(s.Center),
				s.Padding(px(t, 2)),
				s.Radius(px(t, radiusControl)),
				s.Hover(s.Background(k.Hover)),
			).Label(cd.title).OnClick(func() {
				if cd.open != nil {
					cd.open()
					a.bump()
				}
			})
			key := cd.key
			b.Children(func() {
				// Its detail and bar are live (live.go).
				a.liveRegion(func() {
					if cur, ok := a.actCardOf(key); ok {
						taskCardFace(cur, false)
					}
				})
			})
			if cd.action != nil {
				iconButton(cd.action.icon, cd.action.tip).OnClick(func() {
					defer a.bump()
					cd.action.run()
				})
			}
		})
	})
}

// taskJobRow is a running or waiting job as a row of the Tasks page:
// its title, state and progress, and Cancel.
func (a *app) taskJobRow(j jobs.Job) {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	settingBlock("job-"+j.ID, func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 4))).Children(func() {
				title := j.Title
				if title == "" {
					title = j.Kind
				}
				if p := a.dub; p != nil && j.Owner == services.DubOwner+p.ID && p.Source.URL != "" && p.Title != p.Source.URL {
					title = strings.ReplaceAll(title, p.Source.URL, p.Title) // named before the video's title was known
				}
				truncText(title).Style(s.FontSize(px(t, 13)))
				// Its state and bar are live (live.go): the job as it is now.
				id := j.ID
				a.liveRegion(func() {
					j := j
					if cur, ok := a.jobList[id]; ok {
						j = cur
					}
					state := i18n.T("Waiting")
					if j.State == jobs.StateRunning {
						state = stageText(j.Progress.Stage)
						if j.Progress.Fraction >= 0 {
							state += fmt.Sprintf(" · %d%%", int(100*j.Progress.Fraction))
						}
						if j.Kind == services.KindDubFetch {
							state = dubFetchStatus(j.Progress) // with the size and time left
						}
						if f := determinate(j); f > 0 {
							ui.ProgressBar(f).Label(title)
						}
					}
					ui.Text(state).Style(s.FontSize(px(t, 11)), s.TextColor(k.Text3))
				})
			})
			iconButton(icons.CloseCircle, i18n.T("Cancel")).OnClick(func() {
				defer a.bump()
				a.cancelJobByID(j)
			})
		})
	})
}

// taskCardFace is the inside of an activity card's row (Tasks page, the
// bell's popover): the icon in the card's state colour, the title and its
// detail, real progress only. compact is the bell's: no tooltip, a thin
// bar.
func taskCardFace(cd actCard, compact bool) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	col := k.Text2
	switch {
	case cd.danger:
		col = s.Palette.Danger
	case cd.done:
		col = s.Palette.Success
	}
	ui.Icon(cd.icon.Linear).Style(s.Width(px(t, 16)), s.Height(px(t, 16)), s.TextColor(col), s.NoShrink(true))
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 4))).Children(func() {
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center)).Children(func() {
			title := ui.Text(cd.title).Style(s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Grow(1))
			if !compact {
				title.Tooltip(cd.title)
			}
			if cd.detail != "" {
				ui.Text(cd.detail).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
			}
		})
		if cd.frac <= 0 || cd.frac > 1 {
			return
		}
		if !compact {
			ui.ProgressBar(cd.frac).Label(cd.title)
			return
		}
		ui.Box().Key("bar").Style(s.Height(px(t, 3)), s.Radius(px(t, 2)), s.Background(k.G[2])).Children(func() {
			ui.Box().Style(s.Width(s.Percent(float32(cd.frac)*100)), s.Height(px(t, 3)), s.Radius(px(t, 2)), s.Background(k.Accent))
		})
	})
}
