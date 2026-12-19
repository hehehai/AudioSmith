package main

// The Tasks page (/tasks): the activity cards in full (the ActNow family's
// window spec §2.4). What goes on now — a stopped engine, dictation, calls,
// the work of each project, downloads — then every job that runs or
// waits, with its stage, how far it is and Cancel. The sidebar does not
// list it: the cards' "View all", the rail's count and the palette open it.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/jobs"
	"github.com/hehehai/AudioSmith/internal/services"
)

func listIndices(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

func (a *app) tasksPage() {
	c := ui.Current()
	t := c.Theme()
	active := a.activeJobs()
	note := ""
	if n := len(active); n > 0 {
		note = i18n.N(n, "%d job", "%d jobs", n)
	}
	pageHeaderBar(pageHead{title: i18n.T("Tasks"), count: note})
	// One viewport for both groups. buildActivity reuses its backing array;
	// keep the keys and actions fixed until the next structural update.
	cards := slices.Clone(a.actCards)
	ui.List(listIndices(1+len(cards)+len(active)), func(i int) string {
		switch {
		case i == 0:
			return "intro"
		case i <= len(cards):
			return "card-" + cards[i-1].key
		default:
			return "job-" + active[i-len(cards)-1].ID
		}
	}, func(i int, _ ui.ListRow) {
		switch {
		case i == 0:
			caption(i18n.T("What AudioSmith is doing: renders, dubs, takes, exports and downloads go on in the background, a few at a time.")).Style(s.Wrap(true))
			if len(cards) == 0 && len(active) == 0 {
				ui.Box().Style(s.Height(px(t, sp5)))
				emptyState(tasksIcon, i18n.T("Nothing is running."), i18n.T("Renders, dubs, exports and downloads show here while they run."), nil)
			}
		case i <= len(cards):
			if i == 1 {
				taskHeading(i18n.N(len(cards), "Going on · %d", "Going on · %d", len(cards)))
			}
			cd := cards[i-1]
			taskBlock("card-"+cd.key, i-1, len(cards), func() { a.taskControls(cd, false) })
		default:
			j := i - len(cards) - 1
			if j == 0 {
				taskHeading(i18n.N(len(active), "Running and waiting · %d", "Running and waiting · %d", len(active)))
			}
			a.taskJobRow(active[j], j, len(active))
		}
	}).Style(s.Grow(1), s.MinHeight(0), s.Padding(bodyTop(t), gutterR(t), px(t, sp6), gutterL(t))).Key("tasks")
}

func taskHeading(title string) {
	t := curTheme(ui.Current())
	sectionTitleText(title).Style(s.Margin(px(t, sp5), 0, px(t, groupTitleGap), 0))
}

// Like settingGroup, but each row paints its own slice of the group.
func taskBlock(key string, i, n int, body func()) {
	t := curTheme(ui.Current())
	k := tok(t)
	var top, bottom, r1, r2 float32
	if i == 0 {
		top, r1 = px(t, groupPadY), px(t, radiusCard)
	}
	if i == n-1 {
		bottom, r2 = px(t, groupPadY), px(t, radiusCard)
	}
	ui.Column().Key(key).Style(s.Padding(top, px(t, groupPadX), bottom, px(t, groupPadX)), s.Radius(r1, r1, r2, r2), s.Background(k.Sidebar)).Children(func() {
		if i > 0 {
			ui.Box().Style(s.Height(1), s.Background(k.Line.Alpha(0.6)))
		}
		ui.Row().Style(s.Padding(px(t, groupRowPadY), 0), s.Gap(px(t, sp2)), s.Align(s.Center)).Children(body)
	})
}

// Both the bell's compact cards and the Tasks page keep these controls
// in place as progress changes in their faces.
func (a *app) taskControls(cd actCard, compact bool) {
	t := curTheme(ui.Current())
	pad, label := px(t, 2), cd.title
	if compact {
		pad = px(t, 6)
		if !cd.started.IsZero() {
			label += " · " + clock(a.since(cd.started).Seconds())
		} else if cd.detail != "" {
			label += " · " + cd.detail
		}
	}
	b := ui.ButtonBase().Key("open").Style(
		s.Grow(1), s.MinWidth(0), s.Gap(px(t, sp2)), s.Align(s.Center),
		s.Padding(pad), s.Radius(px(t, radiusControl)), s.Hover(s.Background(tok(t).Hover)),
	).Label(label).OnClick(func() {
		if cd.open != nil {
			if compact {
				a.noticesOpen = false
			}
			cd.open()
			a.bump()
		}
	})
	b.Children(func() {
		if !cd.live {
			a.taskCardFace(cd, compact)
			return
		}
		a.liveRegion(func() {
			if cur, ok := a.actCardOf(cd.key); ok {
				a.taskCardFace(cur, compact)
			}
		})
	})
	if cd.action != nil {
		iconButton(cd.action.icon, cd.action.tip).Key("action").OnClick(func() {
			defer a.bump()
			cd.action.run()
		})
	}
}

// taskJobRow is a running or waiting job as a row of the Tasks page:
// its title, state and progress, and Cancel.
func (a *app) taskJobRow(j jobs.Job, i, n int) {
	t := curTheme(ui.Current())
	k := tok(t)
	taskBlock("job-"+j.ID, i, n, func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 4))).Children(func() {
			title := j.Title
			if title == "" {
				title = j.Kind
			}
			if p := a.dub; p != nil && j.Owner == services.DubOwner+p.ID && p.Source.URL != "" && p.Title != p.Source.URL {
				title = strings.ReplaceAll(title, p.Source.URL, p.Title) // named before the video's title was known
			}
			truncText(title).Style(s.FontSize(px(t, 13)))
			// Starting is structural. Waiting rows never need progress ticks.
			if j.State != jobs.StateRunning {
				ui.Text(i18n.T("Waiting")).Style(s.FontSize(px(t, 11)), s.TextColor(k.Text3))
				return
			}
			id := j.ID
			a.liveRegion(func() {
				j := a.jobList[id]
				if j.State != jobs.StateRunning {
					return
				}
				state := stageText(j.Progress.Stage)
				if j.Kind == services.KindDubFetch {
					state = dubFetchStatus(j.Progress) // with the size and time left
				} else if j.Progress.Fraction >= 0 {
					state += fmt.Sprintf(" · %d%%", int(100*j.Progress.Fraction))
				}
				if f := determinate(j); f > 0 {
					ui.ProgressBar(f).Label(title)
				}
				ui.Text(state).Style(s.FontSize(px(t, 11)), s.TextColor(k.Text3))
			})
		})
		iconButton(icons.CloseCircle, i18n.T("Cancel")).OnClick(func() {
			defer a.bump()
			a.cancelJobByID(j)
		})
	})
}

// taskCardFace is the inside of an activity card's row (Tasks page, the
// bell's popover): the icon in the card's state colour, the title and its
// detail, real progress only. compact is the bell's: no tooltip, a thin
// bar.
func (a *app) taskCardFace(cd actCard, compact bool) {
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
			if cd.detail != "" || !cd.started.IsZero() {
				var detail ui.Element
				if cd.started.IsZero() {
					detail = ui.Text(cd.detail)
				} else {
					// Only a mounted, visible card needs a clock. Ticking this label
					// must not rebuild all activity or wake other progress bars.
					tick := ui.NewSignal(0)
					detail = ui.Text(func() string {
						n := tick.Get()
						elapsed := a.since(cd.started)
						afterShown(time.Second-elapsed%time.Second, func() { tick.Set(n + 1) })
						return clock(elapsed.Seconds())
					})
				}
				detail.Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text3), s.SingleLine(true), s.NoShrink(true))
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
