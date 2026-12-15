package main

// Whole dialogue's references (thread #83): the dialogue model clones
// each character from a reference, and copies its noise, loudness,
// intonation and pace. Under the switch, folded: each character's
// reference and what the checker says about it for dialogue. A designed
// voice without a reference gets one before the story renders
// (lfMakeReferences); the render then starts by itself.

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/dsp/refcheck"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/services"
)

// storyDialogueRefs lists the characters' references.
func (a *app) storyDialogueRefs(p *lfPage, locked bool) {
	c := ui.Current()
	t := curTheme(c)
	var cast []services.CastMember
	for _, m := range p.doc.Cast {
		if m.Voice != "" {
			cast = append(cast, m)
		}
	}
	if len(cast) == 0 {
		return
	}
	missing := 0
	for _, m := range cast {
		if v := a.findVoice(m.Voice); v != nil && needsReference(v) {
			missing++
		}
	}
	var trailing func()
	if missing > 0 {
		trailing = func() { caption(i18n.T("%d to make", missing)).Style(s.SingleLine(true), s.NoShrink(true)) }
	}
	openSig := ui.NewSignal(p.open["dialogue-refs"])
	ui.Watch(openSig.Get, func(v, _ bool) { p.open["dialogue-refs"] = v })
	collapsible(i18n.T("Character references"), openSig, trailing, func() {
		for _, m := range cast {
			ui.Row().Key("dref-"+m.ID).Style(s.Gap(px(t, sp2)), s.Align(s.Start)).Children(func() {
				ui.Text(m.Name).Style(s.FontSize(px(t, fsCaption)), s.FontWeight(600), s.Width(px(t, 96)), s.SingleLine(true), s.Ellipsis("…"), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(px(t, 2))).Children(func() {
					a.dialogueRefStatus(m.Voice, locked)
				})
			})
		}
	})
}

// dialogueRefStatus says where a voice's dialogue reference comes from.
func (a *app) dialogueRefStatus(ref string, locked bool) {
	c := ui.Current()
	if strings.HasPrefix(ref, services.SpeakerRef) {
		caption(i18n.T("A short sample in this voice is made first."))
		return
	}
	v := a.findVoice(ref)
	switch {
	case v == nil:
		caption(voiceGone()) // voices_delete.go
	case v.Kind == core.VoiceBuiltin:
		caption(i18n.T("A short sample in this voice is made first."))
	case a.refMaking(v.ID) != nil:
		done, total := a.refMaking(v.ID).progress()
		ui.Row().Style(s.Gap(px(curTheme(c), sp1)), s.Align(s.Center)).Children(func() {
			ui.Spinner()
			caption(i18n.T("Making a reference… %d of %d takes", done, total))
		})
	case needsReference(v):
		caption(i18n.T("No reference yet: it is made before the story renders."))
		if err := a.refFailed(v.ID); err != "" {
			caption(i18n.T("Could not make the reference: %s", err)).Style(s.TextColor(s.Palette.Warning))
		}
		id := v.ID
		ui.Row().Children(func() {
			ghostButton(i18n.T("Make reference")).Disabled(locked).OnClick(func() {
				defer a.bump()
				if v := a.findVoice(id); v != nil {
					a.makeReference(v, nil)
				}
			})
		})
	case v.RefCheck != nil:
		refCheckView("dref-check-"+v.ID, v.RefCheck, refcheck.UseDialogue)
	case v.Locked:
		caption(i18n.T("Its locked take."))
	default:
		caption(i18n.T("Its own clip."))
	}
}

// lfMakeReferences makes the references a story's designed voices lack
// before it renders, when whole dialogue or the story's model clones
// them, and has those made from a voice heard once (#93); then runs
// again. It reports whether it is making or checking any (the caller
// waits). A voice whose reference failed is not tried again here (Make
// reference in its menu does).
func (a *app) lfMakeReferences(p *lfPage, again func()) bool {
	book := p.kind == core.ProjectAudiobook && p.doc.Production.Dialogue && len(p.blocks) > 0 // its passages' speakers (thread #88)
	if !book && (p.kind != core.ProjectStory || !(p.doc.Production.Dialogue || clonesDesign(entryFor(p.doc.Model)))) {
		return false
	}
	speakers := map[string]bool{}
	for _, ch := range p.spec.Chapters {
		for _, l := range ch.Lines {
			if l.Block > 0 && l.Character != "" && len(l.Spans) > 0 {
				speakers[l.Spans[0].Voice] = true
			}
		}
	}
	var vs []*core.Voice
	for key, t := range p.spec.Voices {
		if book && !speakers[key] {
			continue
		}
		if v := a.findVoice(t.VoiceID); a.refWork(v) {
			vs = append(vs, v)
		}
	}
	if len(vs) == 0 {
		return false
	}
	n, checking := a.ensureReferences(vs, again)
	if n == 0 {
		return checking > 0 // heard first (#93): quick, no note
	}
	if book {
		a.toast(i18n.N(n, "Making a reference for %d voice first: the book renders after it.", "Making references for %d voices first: the book renders after them.", n))
		return true
	}
	a.toast(i18n.N(n, "Making a reference for %d voice first: the story renders after it.", "Making references for %d voices first: the story renders after them.", n))
	return true
}
