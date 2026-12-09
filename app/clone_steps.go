package main

// Quick clone's steps (0.5 F4): one guided page with a step indicator
// and one primary per step. 添加录音 (a file or the microphone) → 检查
// (the part kept, the reference check and cleaning, the transcript;
// 「下一步」) → 命名保存 (name, portrait, style and language; 「保存音色」)
// → 完成: 「试听」, 「用于文字转语音」, the detail, another clone. A clip
// read moves to 检查 by itself; a step done is a link back to it.

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/dsp/refcheck"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// Quick clone's steps (cloneState.step).
const (
	cloneAdd = iota
	cloneCheck
	cloneName
	cloneDone
)

// syncStep keeps the step in line with the clip: no clip is step 1
// (unless a voice was just saved); a clip read moves on to 检查.
func (s *cloneState) syncStep() {
	switch {
	case s.step == cloneDone:
	case !s.hasClip():
		s.step = cloneAdd
	case s.step == cloneAdd:
		s.step = cloneCheck
	}
}

// cloneStepper is the step indicator.
func (a *app) cloneStepper() {
	s := &a.clone
	last := i18n.T("Name and save")
	if s.replaceFor != "" {
		last = i18n.T("Replace")
	}
	labels := []string{i18n.T("Add a recording"), i18n.T("Check"), last, i18n.T("Done")}
	var back func(int)
	if s.step != cloneDone {
		back = func(i int) {
			defer a.bump()
			if i == cloneAdd {
				a.cloneChangeClip()
				return
			}
			s.step = i
		}
	}
	stepper("clone-steps", labels, s.step, back)
}

// cloneChangeClip drops the clip: back to step 1.
func (a *app) cloneChangeClip() {
	s := &a.clone
	a.pl.Stop()
	s.gen++
	a.dropCloneWork(s.work, s.original)
	s.work, s.original, s.peaks, s.err, s.busy = "", "", nil, "", ""
	s.step = cloneAdd
}

// cloneCheckFoot is 检查's foot: why the clip can't go on yet, and
// 「下一步」.
func (a *app) cloneCheckFoot() {
	c := ui.Current()
	t := curTheme(c)
	s := &a.clone
	problem := a.cloneProblem()
	ui.Row().Key("clone-check-foot").Style(style.Gap(px(t, sp2)), style.Align(style.Center)).Children(func() {
		ghostButton("‹ " + i18n.T("Change clip")).OnClick(func() {
			defer a.bump()
			a.cloneChangeClip()
		})
		ui.Spacer()
		if problem != "" {
			caption(problem).Style(style.Shrink(1), style.MinWidth(0))
		}
		primaryButton(i18n.T("Next") + " ›").Disabled(problem != "").OnClick(func() {
			defer a.bump()
			s.step = cloneName
		})
	})
}

// cloneDoneView is the last step: the voice saved, its reference's
// grade, and the hand-offs.
func (a *app) cloneDoneView() {
	s := &a.clone
	v := a.findVoice(s.savedID)
	if v == nil {
		s.step = cloneAdd
		return
	}
	a.savedVoiceCard("clone-done", "clone", v, func() {
		if v.RefCheck != nil {
			refCheckView("done-check", v.RefCheck, refcheck.UseClone)
		}
	})
	ui.Row().Children(func() {
		ghostIconButton(icons.AddCircle, i18n.T("Clone another voice")).Label(i18n.T("Clone another voice")).OnClick(func() {
			defer a.bump()
			a.resetClone("")
		})
	})
}
