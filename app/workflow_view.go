package main

// The Workflows page (/workflows): the library and the step palette on
// the left, the toolbar and the canvas in the middle, the step's details
// or the run on the right.

import (
	"context"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

var workflowsIcon = icons.Structure

// wfRailWidth is the library rail's width; wfPanelWidth the step/run
// panel's.
const (
	wfRailWidth  = 220
	wfPanelWidth = inspectorWidth + 40
)

// wfLayout says where the rail and the step/run panel go: beside the
// canvas (inline) when it keeps 480 DIPs, else in drawers over it.
func (a *app) wfLayout() (railInline, panelInline bool) {
	c := ui.Current()
	t := c.Theme()
	w := a.pageWidth()
	rail, panel := px(t, wfRailWidth), px(t, wfPanelWidth)
	railInline = w-rail >= px(t, 560)
	if railInline && !a.wfRailHide {
		w -= rail
	}
	panelInline = w-laneWidth(t, panel) >= px(t, 480)
	return railInline, panelInline
}

// workflowsPage is /workflows.
func (a *app) workflowsPage() {
	c := ui.Current()
	t := c.Theme()
	k := tok(t)
	// A workflow open: its name, under Workflows.
	head := pageHead{title: i18n.T("Workflows"), count: listCount(len(a.wfList), true)}
	if a.wf != nil && a.wf.Name != "" {
		head = pageHead{title: a.wf.Name, parent: i18n.T("Workflows"), count: head.count}
	}
	railInline, panelInline := a.wfLayout()
	railShown := (railInline && !a.wfRailHide) || (!railInline && a.wfRailOpen)
	// In a drawer, the panel opens when a step is chosen or a run starts.
	if !panelInline && a.wf != nil {
		if a.wfSel != "" && a.wfSel != a.wfPanelFor {
			a.wfPanelOpen = true
		}
		if a.wfPanel != a.wfPanelSeen && a.wfPanel == wfPanelRun {
			a.wfPanelOpen = true
		}
	}
	a.wfPanelFor, a.wfPanelSeen = a.wfSel, a.wfPanel
	panelShown := a.wf != nil && (panelInline || a.wfPanelOpen)
	head.tools = func(bool) {
		tip := i18n.T("Show workflows and steps")
		if railShown {
			tip = i18n.T("Hide workflows and steps")
		}
		panelToggle(icons.PanelLeft, railShown, tip).OnClick(func() {
			defer a.bump()
			if railInline {
				a.wfRailHide = !a.wfRailHide
			} else {
				a.wfRailOpen = !a.wfRailOpen
			}
		})
		if a.wf != nil && !panelInline {
			tip := i18n.T("Show the step and the run")
			if panelShown {
				tip = i18n.T("Hide the step and the run")
			}
			panelToggle(icons.PanelRight, panelShown, tip).OnClick(func() {
				defer a.bump()
				a.wfPanelOpen = !panelShown
			})
		}
		a.wfHeaderActions()
	}
	pageHeaderBar(head)
	rail := func() {
		// Docked at the page's left, its titles start on the page gutter.
		lead := px(t, sp3)
		if railInline {
			lead = gutterL(t)
		}
		ui.Column().Style(style.Padding(bodyTop(t), px(t, sp3), px(t, sp4), lead), style.Gap(px(t, sp2))).Children(func() { a.wfRail() })
	}
	panel := func() {
		ui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			ui.Row().Style(style.Padding(px(t, sp2), px(t, sp3)), style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
				segmentedTabs("wf-panel-tabs", usePtr(a, &a.wfPanel), i18n.T("Step"), i18n.T("Run")).Label(i18n.T("Panel")).Style(style.Grow(1))
				if !panelInline {
					iconButton(icons.Close, i18n.T("Close")).OnClick(func() {
						a.wfPanelOpen = false
						a.bump()
					})
				}
			})
			ui.Box().Style(style.Height(1), style.Background(k.Line))
			scrollView(a, "wf-panel-scroll").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				animatedTabContent("wf-panel", a.wfPanel, func() {
					ui.Column().Style(style.Padding(px(t, panelPad)), style.Gap(px(t, sp3))).Children(func() {
						if a.wfPanel == wfPanelRun {
							a.wfRunPanel()
						} else {
							a.wfInspector()
						}
					})
				})
			})
		})
	}
	ui.Row().Style(style.Grow(1), style.MinHeight(0), style.Align(style.Stretch), style.BorderColor(k.Line), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		if railShown && railInline {
			scrollView(a, "wf-rail").Style(style.Width(px(t, wfRailWidth)), style.NoShrink(true), style.Background(k.Subtle)).Children(rail)
			ui.Box().Style(style.Width(1), style.Background(k.Line))
		}
		ui.Column().Key("wf-middle").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			if a.wf == nil {
				a.wfEmpty()
				return
			}
			// The toolbar ends laneGap before the step/run panel: in its
			// lane, or, while the panel floats over the canvas, its
			// controls move left of it so zoom and fit stay in reach.
			right := gutterRBeside(t, px(t, wfPanelWidth), panelShown && panelInline)
			if panelShown && !panelInline {
				mid := a.pageWidth()
				if railShown && railInline {
					mid -= px(t, wfRailWidth) + 1
				}
				right = max(gutterR(t), min(px(t, wfPanelWidth)+laneGap(t), mid-px(t, 260)))
			}
			left := gutterL(t) // on the page's edge, its tools start on the gutter
			if railShown && railInline {
				left = px(t, sp3)
			}
			a.wfToolbar(left, right)
			ui.Box().Style(style.Height(1), style.Background(k.Line))
			a.wfCanvasView()
		})
		// Too narrow for the rail: a floating list from the left.
		a.floating(floatPanel{key: "wf-rail-drawer", label: i18n.T("Workflows and steps"), w: px(t, wfRailWidth+20), left: true,
			close: func() { a.wfRailOpen = false }}, railShown && !railInline, rail)
		// The step and the run: in its lane, or over the canvas.
		var build func()
		var esc func()
		if a.wf != nil {
			build = panel
		}
		if !panelInline {
			esc = func() { a.wfPanelOpen = false }
		}
		a.floating(floatPanel{key: "wf-panel", label: i18n.T("Step and run"), w: px(t, wfPanelWidth), lane: panelInline,
			fill: true, close: esc}, panelShown, build)
	})
	a.wfConfirmDialog()
}

// wfHeaderActions are Run / Cancel.
func (a *app) wfHeaderActions() {
	if a.wf == nil {
		return
	}
	if a.wfBusy() {
		headerFit(uiButton(i18n.T("Cancel run")).Key("wf-cancel")).OnClick(func() {
			defer a.bump()
			a.wfCancel()
		})
		return
	}
	label := i18n.T("Run workflow")
	if a.wfResumable() {
		label = i18n.T("Resume")
	}
	primaryButton(label).Label(label).Tooltip(i18n.T("Run every item through the steps")).OnClick(func() {
		defer a.bump()
		a.wfStart(false)
	})
}

// wfResumable reports whether the last run stopped before its end.
func (a *app) wfResumable() bool {
	r := a.wfRun
	if r == nil || a.wfStale() {
		return false
	}
	if r.State == workflow.RunCancelled || r.State == workflow.RunRunning {
		return true
	}
	if r.State == workflow.RunFailed {
		done, _, total := r.Counts()
		return done < total
	}
	return false
}

// wfEmpty is the page without a workflow: the templates.
func (a *app) wfEmpty() {
	c := ui.Current()
	t := curTheme(c)
	ui.Column().Key("wf-empty-page").Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(px(t, sp3)), style.Padding(px(t, sp6))).Children(func() {
		ui.Icon(workflowsIcon.Linear).Style(style.Width(px(t, 40)), style.Height(px(t, 40)), style.TextColor(tok(t).Text3))
		ui.Text(i18n.T("Design a voice workflow")).Style(style.FontSize(px(t, fsSection)), style.FontWeight(600))
		ui.Text(i18n.T("Chain steps — speak, transcribe, translate, convert, normalize, export — and run up to 50 scripts or clips through them. Steps save as you go; a run you stop resumes where it stopped.")).
			Style(style.TextColor(tok(t).Text2), style.MaxWidth(px(t, 520)), style.TextAlign(style.Center))
		if !a.wfLoaded {
			return
		}
		ui.Row().Style(style.Gap(px(t, sp2)), style.Wrap(true), style.Justify(style.Center), style.MaxWidth(px(t, 640))).Children(func() {
			primaryButton(i18n.T("New workflow")).OnClick(func() {
				defer a.bump()
				a.wfNew("")
			})
			for _, tp := range workflow.Templates {
				uiButton(workflow.TemplateName(tp.ID)).Key("wf-empty-" + tp.ID).Tooltip(workflow.TemplateAbout(tp.ID)).OnClick(func() {
					defer a.bump()
					a.wfNew(tp.ID)
				})
			}
		})
	})
}

// wfRail is the library, the templates and the step palette.
func (a *app) wfRail() {
	c := ui.Current()
	t := curTheme(c)
	kt := tok(t)
	ui.Row().Style(style.Align(style.Center)).Children(func() {
		ui.Text(i18n.T("Workflows")).Style(style.FontSize(px(t, fsCaption)), style.FontWeight(600), style.TextColor(kt.Text2), style.Grow(1))
		iconButton(icons.AddCircle, i18n.T("New workflow")).Menu(func(m *ui.Menu) {
			m.Item(i18n.T("New workflow")).OnClick(func() {
				defer a.bump()
				a.wfNew("")
			})
			m.Separator()
			for _, tp := range workflow.Templates {
				m.Item(workflow.TemplateName(tp.ID)).OnClick(func() {
					defer a.bump()
					a.wfNew(tp.ID)
				})
			}
		})
	})
	if a.wfLoaded && len(a.wfList) == 0 {
		caption(i18n.T("No workflows yet."))
	}
	ui.Column().Key("wf-list").Style(style.Gap(2)).Children(func() {
		for _, r := range a.wfList {
			a.wfListRow(r)
		}
	})
	ui.Box().Style(style.Height(1), style.Background(kt.Line), style.Margin(px(t, sp1), 0))
	ui.Row().Style(style.Gap(px(t, 6)), style.Align(style.Center)).Children(func() {
		ui.Text(i18n.X("workflow", "Steps")).Style(style.FontSize(px(t, fsCaption)), style.FontWeight(600), style.TextColor(kt.Text2), style.Grow(1))
		infoTip(i18n.T("Click to add after the selected step, or drag onto the canvas."))
	})
	locked := a.wfLocked()
	ui.Column().Key("wf-palette").Style(style.Gap(4)).Children(func() {
		for _, k := range workflow.Kinds {
			kk := k
			b := ui.ButtonBase().Key("wf-pal-"+string(k)).Label(i18n.T("Add %s", k.Label())).Tooltip(k.About()).Disabled(locked).
				Style(style.Padding(px(t, 5), px(t, 8)), style.Radius(px(t, radiusControl)), style.Gap(px(t, sp2)), style.Align(style.Center))
			if !locked {
				b.Style(style.Hover(style.Background(kt.Hover))).Drag(kk)
			}
			b.Children(func() {
				ui.Icon(wfKindIcons[kk].Linear).Style(style.Width(px(t, 16)), style.Height(px(t, 16)), style.TextColor(kt.Text2), style.NoShrink(true))
				ui.Text(kk.Label()).Style(style.FontSize(px(t, 13)), style.SingleLine(true), style.Grow(1), style.MinWidth(0))
			})
			b.OnClick(func() {
				defer a.bump()
				a.wfAddStep(kk, -1, -1)
			})
		}
	})
}

// wfListRow is a workflow in the library: open, rename, duplicate, delete.
func (a *app) wfListRow(r store.WorkflowRecord) {
	c := ui.Current()
	t := curTheme(c)
	id := r.ID
	open := a.wf != nil && a.wf.ID == id
	if a.wfRenaming == id {
		uiTextInput(usePtr(a, &a.wfRenameTx)).OnSubmit(func() {
			a.wfRename(id, a.wfRenameTx)
			a.bump()
		}).Key("wf-rename-"+id).Label(i18n.T("Name")).AutoFocus().OnShortcut(0, ui.KeyEscape, func() {
			a.wfRenaming = ""
			a.bump()
		})
		return
	}
	k := tok(t)
	row := ui.ButtonBase().Key("wf-row-"+id).Label(r.Name).Style(style.Padding(px(t, 4), px(t, 4), px(t, 4), px(t, 8)), style.Radius(px(t, radiusControl)), style.Gap(px(t, 6)), style.Align(style.Center))
	if open {
		row.Style(style.Background(k.Selected))
	} else {
		row.Style(style.Hover(style.Background(k.Hover)))
	}
	menu := func(m *ui.Menu) {
		m.Item(i18n.T("Rename")).OnClick(func() {
			defer a.bump()
			a.wfRenaming, a.wfRenameTx = id, r.Name
		})
		m.Item(i18n.T("Duplicate")).OnClick(func() {
			defer a.bump()
			if !open {
				a.wfOpen(id)
			}
			a.wfDuplicateID(id)
		})
		m.Separator()
		m.Item(i18n.T("Delete")).OnClick(func() {
			defer a.bump()
			a.wfConfirm, a.wfAsk = id, true
		})
	}
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			name := ui.Text(firstOf(r.Name, i18n.T("Untitled workflow"))).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			if open {
				name.Style(style.FontWeight(600))
			}
			if s := wfRecordState(r); s != "" {
				ui.Text(s).Style(style.FontSize(px(t, fsMicro)), style.TextColor(k.Text2), style.SingleLine(true))
			}
		})
		moreMenu("", menu)
	})
	cardMenu(row, menu) // the ⋯'s items on a secondary click too
	if !open {
		row.OnClick(func() {
			a.wfOpen(id)
			a.bump()
		})
	}
}

// wfDuplicateID duplicates a workflow of the list.
func (a *app) wfDuplicateID(id string) {
	if a.wf != nil && a.wf.ID == id {
		a.wfDuplicate()
		return
	}
	svc := a.wfSvc
	a.background(func() {
		w, _, err := svc.Get(context.Background(), id)
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not open the workflow: %v", err))
				return
			}
			a.wf = w
			a.wfDuplicate()
		})
	})
}

// wfRecordState is a list row's second line.
func wfRecordState(r store.WorkflowRecord) string {
	switch workflow.RunState(r.State) {
	case workflow.RunRunning:
		return i18n.T("Running · %d/%d", r.Done, r.Items)
	case workflow.RunDone:
		return i18n.N(r.Done, "%d item ready", "%d items ready", r.Done)
	case workflow.RunFailed:
		return i18n.T("Stopped · %d/%d ready", r.Done, r.Items)
	case workflow.RunCancelled:
		return i18n.T("Cancelled · %d/%d ready", r.Done, r.Items)
	}
	return ""
}

// wfToolbar is above the canvas: zoom, fit, remove; left and right are
// its room at its ends (the page's gutters, the panel's lane and the
// drawer over it).
func (a *app) wfToolbar(left, right float32) {
	c := ui.Current()
	t := curTheme(c)
	rep := a.wfReport()
	ui.Row().Key("wf-toolbar").Style(style.Padding(bodyTop(t), right, px(t, sp2), left), style.Gap(px(t, sp1)), style.Align(style.Center)).Children(func() {
		if n := rep.Errors(); n > 0 {
			label := i18n.N(n, "%d problem", "%d problems", n)
			b := ghostBase().Style(style.Height(iconSide(t)), style.Padding(0, px(t, 8)), style.Gap(px(t, sp1)), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Label(label)
			b.Children(func() {
				ui.Icon(icons.DangerCircle.Linear).Style(style.Width(px(t, 14)), style.Height(px(t, 14)), style.TextColor(style.Palette.Danger))
				ui.Text(label).Style(style.FontSize(px(t, fsCaption)), style.TextColor(style.Palette.Danger), style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
			})
			b.OnClick(func() {
				defer a.bump()
				a.wfPanel = wfPanelRun
			})
		} else if a.wf != nil && len(a.wf.Nodes) > 0 {
			caption(i18n.N(rep.Items, "Ready · %d item", "Ready · %d items", rep.Items)).Style(style.SingleLine(true), style.Ellipsis("…"), style.MinWidth(0))
		}
		if a.wfLocked() && a.wfBusy() {
			iconMark(icons.LockKeyhole, tok(t).Text2, i18n.T("Locked while it runs"))
		}
		ui.Box().Style(style.Grow(1))
		del := a.wfSel != "" || a.wfSelEdge != ""
		if del {
			iconButton(icons.TrashBinMinimalistic, i18n.T("Remove")).Disabled(a.wfLocked()).
				Tooltip(i18n.T("Remove the selected step or link (Delete)")).OnClick(func() {
				a.wfRemoveSelected()
				a.bump()
			})
		}
		iconButton(icons.MagnifierZoomOut, i18n.T("Zoom out")).Tooltip(i18n.T("Zoom out (⌘−)")).OnClick(func() {
			defer a.bump()
			a.wfZoom(1 / 1.2)
		})
		zoom := itoa(int(a.wf.View.Zoom*100+0.5)) + "%"
		zb := ghostBase().Style(style.Height(iconSide(t)), style.Padding(0, px(t, 6)), style.Align(style.Center)).Label(i18n.T("Actual size")).Tooltip(i18n.T("Actual size (⌘0)"))
		zb.Children(func() {
			ui.Text(zoom).Style(style.FontSize(px(t, fsCaption)), style.TextColor(tok(t).Text2), style.SingleLine(true))
		})
		zb.OnClick(func() {
			defer a.bump()
			a.wfResetZoom()
		})
		iconButton(icons.MagnifierZoomIn, i18n.T("Zoom in")).Tooltip(i18n.T("Zoom in (⌘=)")).OnClick(func() {
			defer a.bump()
			a.wfZoom(1.2)
		})
		iconButton(icons.FullScreenSquare, i18n.T("Fit")).Tooltip(i18n.T("Show every step")).OnClick(func() {
			defer a.bump()
			a.wfFit()
		})
	})
}

// wfConfirmDialog asks before deleting a workflow.
func (a *app) wfConfirmDialog() {
	if !a.wfAsk {
		return
	}
	id := a.wfConfirm
	name := ""
	if i := slices.IndexFunc(a.wfList, func(r store.WorkflowRecord) bool { return r.ID == id }); i >= 0 {
		name = a.wfList[i].Name
	}
	ui.AlertDialog(usePtr(a, &a.wfAsk), i18n.T("Delete “%s”?", name), i18n.T("The workflow, its last run and the results kept in the app are deleted. Files it exported stay."),
		ui.AlertButton{Label: i18n.T("Delete"), Destructive: true, OnClick: func() {
			a.wfAsk = false
			a.wfDelete(id)
			a.bump()
		}},
		ui.AlertButton{Label: i18n.T("Cancel"), OnClick: func() {
			a.wfAsk = false
			a.bump()
		}},
	)
}
