package main

// Deleting a voice (#108): the confirmation says where the voice is
// used, the delete can be undone from its toast for a few seconds (the
// voice's files wait in the library's trash, services/voices_trash.go),
// and the places that named it show it as deleted, to choose another.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dub"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/oplog"
	"github.com/hehehai/AudioSmith/internal/store"
	"github.com/hehehai/AudioSmith/internal/workflow"
)

// undoTime starts when the toast shows (it may wait while hidden).
// Hovering or focusing its button pauses MyGo's timer.
const undoTime = 10 * time.Second

// voiceUsage is where a voice is used, for the delete's confirmation.
type voiceUsage struct {
	id    string
	takes int
	// places name where the voice is chosen: stories, books, dubs and
	// workflows by title, the Studio, the batch queue, calls, agents.
	places []string
}

// askDeleteVoice asks before deleting a voice, saying where it is used
// once that is known.
func (a *app) askDeleteVoice(id string) {
	a.deleteVoice, a.deleteOpen, a.deleteUsage = id, true, nil
	a.loadDeleteUsage(id)
}

// loadDeleteUsage finds where voice id is used, in the background.
func (a *app) loadDeleteUsage(id string) {
	var here []string
	if a.studioVoice == id {
		here = append(here, i18n.T("Studio"))
	}
	if a.batch.settings.Voice == id {
		here = append(here, i18n.T("Batch dubbing"))
	}
	if a.prefs.Calls.Voice == id {
		here = append(here, i18n.T("Phone calls"))
	}
	for _, b := range a.prefs.API.Bindings {
		if b.Voice == id {
			here = append(here, i18n.T("Agent “%s”", firstOf(b.Label, b.Client)))
		}
	}
	voices, dubs, wfs := a.lib.svc.Voices, a.dubSvc, a.wfSvc
	a.background(func() {
		ctx := context.Background()
		u := voiceUsage{id: id}
		if vu, err := voices.Usage(ctx, id); err == nil {
			u.takes = vu.Takes
			for _, p := range vu.Projects {
				u.places = append(u.places, quoteTitle(p.Title))
			}
		}
		if dubs != nil {
			if recs, err := dubs.List(ctx, store.DubQuery{AllBatches: true, Limit: 500}); err == nil {
				for _, r := range recs {
					if p, err := dubs.Get(ctx, r.ID); err == nil && dubUsesVoice(p.Cast, p.Segments, id) {
						u.places = append(u.places, quoteTitle(firstOf(p.Title, i18n.T("Untitled"))))
					}
				}
			}
		}
		if wfs != nil {
			if recs, err := wfs.List(ctx); err == nil {
				for _, r := range recs {
					if w, _, err := wfs.Get(ctx, r.ID); err == nil && slices.ContainsFunc(w.Nodes, func(n workflow.Node) bool { return n.P.Voice == id }) {
						u.places = append(u.places, quoteTitle(firstOf(w.Name, i18n.T("Untitled workflow"))))
					}
				}
			}
		}
		u.places = append(u.places, here...)
		a.post(func() {
			if a.deleteVoice == id {
				a.deleteUsage = &u
			}
		})
	})
}

// quoteTitle quotes a title as the language does: “A”, 《A》.
func quoteTitle(s string) string { return i18n.T("“%s”", s) }

// usageText says where a voice is used, for its delete's confirmation:
// "" when nowhere.
func usageText(u *voiceUsage) string {
	if u == nil || len(u.places) == 0 {
		return ""
	}
	const most = 3
	names := u.places
	more := ""
	if len(names) > most {
		names, more = names[:most], "…"
	}
	return i18n.N(len(u.places), "It is used in %[2]s%[3]s. After it is deleted, choose another voice there.",
		"It is used in %[1]d places: %[2]s%[3]s. After it is deleted, choose another voice there.",
		len(u.places), strings.Join(names, i18n.T(", ")), more)
}

func (a *app) voiceDeleteAlert() {
	modalAlertDialogDynamic(usePtr(a, &a.deleteOpen), func() (string, string, []ui.AlertButton) {
		v := a.findVoice(a.deleteVoice)
		if v == nil {
			a.deleteOpen = false
			return "", "", nil
		}
		msg := i18n.T("Its reference, samples and portrait are deleted too. Takes made with it stay.")
		switch u := a.deleteUsage; {
		case u == nil || u.id != v.ID:
			msg += "\n\n" + i18n.T("Checking where it is used…")
		case usageText(u) != "":
			msg = usageText(u) + "\n\n" + msg
		}
		vid, vname := v.ID, v.Name
		return i18n.T("Delete “%s”?", vname), msg, []ui.AlertButton{
			{Label: i18n.T("Cancel")},
			{Label: i18n.T("Delete voice"), Destructive: true, OnClick: func() {
				places := 0
				if u := a.deleteUsage; u != nil && u.id == vid {
					places = len(u.places)
				}
				oplog.Info("voice.delete.ask", "id", vid, "name", vname, "places", places)
				a.deleteVoiceNow(vid)
				a.bump()
			}},
		}
	})
}

type voiceDeletion struct{ id string }

// voiceDeletes owns successful Trash operations, not the window: a toast
// may be waiting for the window to show, or its post may never run. An
// operation (rather than the voice ID) is claimed just once by Undo, the
// toast closing, or quit. A later delete of the same voice is independent.
type voiceDeletes struct {
	mu      sync.Mutex
	pending map[*voiceDeletion]bool // nil after the windows close
	work    sync.WaitGroup          // Trash, Restore and Purge, started on the main thread
}

// keep hands the files to the UI for Undo. If quit already took the
// pending deletes, the Trash worker itself must remove the files.
func (q *voiceDeletes) keep(d *voiceDeletion) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.pending == nil {
		return false
	}
	q.pending[d] = true
	return true
}

func (q *voiceDeletes) claim(d *voiceDeletion) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	ok := q.pending[d]
	delete(q.pending, d)
	return ok
}

func (a *app) voiceDeleteWork(fn func()) {
	q := &a.deletes
	q.work.Add(1)
	a.background(func() {
		defer q.work.Done()
		fn()
	})
}

// drainVoiceDeletes ends the Undo window. Called on the main thread,
// first in OnWillQuit, again (or only) in OnQuit. The caller waits with
// the other bounded quit steps, before the library closes.
func (a *app) drainVoiceDeletes() func() {
	q := &a.deletes
	q.mu.Lock()
	pending := q.pending
	q.pending = nil
	q.mu.Unlock()
	if len(pending) != 0 {
		svc := a.lib.svc.Voices
		q.work.Go(func() {
			defer recoverLog("purging deleted voices")
			for d := range pending {
				svc.Purge(d.id)
			}
		})
	}
	return q.work.Wait
}

// deleteVoiceNow deletes a voice in the background; VoiceChanged updates
// the views. Its toast offers Undo for a few seconds.
func (a *app) deleteVoiceNow(id string) {
	if a.pl.Current() == "voice:"+id {
		a.pl.Stop()
	}
	svc, q := a.lib.svc.Voices, &a.deletes
	d := &voiceDeletion{id: id}
	a.voiceDeleteWork(func() {
		if err := svc.Trash(context.Background(), id); err != nil {
			a.post(func() { a.toastWarn(i18n.T("Could not delete: %v", err)) })
			return
		}
		if !q.keep(d) {
			svc.Purge(id)
			return
		}
		a.post(func() {
			a.toastAction(ui.Toast{
				ID: "voice-deleted-" + id, Title: i18n.T("Voice deleted"), Timeout: undoTime,
				Action: i18n.T("Undo"), OnAction: func() {
					if q.claim(d) {
						a.undoDeleteVoice(id)
					}
				},
				OnClose: func() {
					// MyGo closes the toast before calling OnAction. Give
					// Undo first claim, even if Restore will run later.
					purge := func() {
						if q.claim(d) {
							a.voiceDeleteWork(func() { svc.Purge(id) })
						}
					}
					if a.uiCtx != nil {
						a.uiCtx.Post(purge)
					} else {
						purge()
					}
				},
			})
		})
	})
}

// undoDeleteVoice brings a deleted voice back from the trash.
func (a *app) undoDeleteVoice(id string) {
	svc := a.lib.svc.Voices
	a.voiceDeleteWork(func() {
		v, err := svc.Restore(context.Background(), id)
		a.post(func() {
			if err != nil {
				a.toastWarn(i18n.T("Could not restore the voice: %v", err))
				return
			}
			a.toast(i18n.T("Restored “%s”", v.Name))
		})
	})
}

// dubUsesVoice reports whether a dub's cast or one of its lines names
// voice id.
func dubUsesVoice(cast map[string]string, segs []dub.Segment, id string) bool {
	for _, v := range cast {
		if v == id {
			return true
		}
	}
	return slices.ContainsFunc(segs, func(s dub.Segment) bool { return s.Voice == id })
}

// voiceGone names a voice reference whose saved voice is no longer in
// the library: the places that named it show this, to choose another.
func voiceGone() string { return i18n.T("Voice deleted") }
