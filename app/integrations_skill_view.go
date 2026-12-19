package main

// The agent skill's card on the agent pages (thread #34), under the
// setup prompt: what the skill is, Install skill… (Claude Code, Codex,
// Cursor: writes the user-level SKILL.md after a confirmation), Save
// skill… and Copy skill. integrations_skill*.go make the text.

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/hehehai/AudioSmith/internal/i18n"
	"github.com/hehehai/AudioSmith/internal/icons"
)

// skillWhere is the ⓘ of the card: where the agent reads skills.
func skillWhere(slug string) string {
	switch slug {
	case "claude-code":
		return i18n.T("Claude Code reads skills from %s (all projects) or a project's %s.", "~/.claude/skills", ".claude/skills")
	case "codex":
		return i18n.T("Codex reads skills from %s (all projects) or a repository's %s.", "~/.agents/skills", ".agents/skills")
	case "cursor":
		return i18n.T("Cursor reads skills from %s (all projects) or a project's %s; it also reads %s and %s.", "~/.cursor/skills", ".cursor/skills", "~/.claude/skills", "~/.agents/skills")
	case "workbuddy":
		return i18n.T("WorkBuddy reads skills from %s (or %s when ~/.workbuddy is used).", "~/.workbuddy-ai/skills", "~/.workbuddy/skills")
	case "dsh":
		return i18n.T("DSH (DeepSeek Harness) reads skills from %s.", "~/.dsh/skills")
	case "qwen":
		return i18n.T("QwenWork reads skills from %s.", "~/.qwenworkcn/skills")
	case "gemini-cli":
		return i18n.T("Gemini CLI reads skills from %s (all projects) or a project's %s.", "~/.gemini/skills", ".gemini/skills")
	}
	return i18n.T("Agents that read Agent Skills want a folder named %s with this SKILL.md in their skills folder, often %s. For other agents, paste the text after its frontmatter into their instructions.", skillName, "~/.agents/skills")
}

// agentSkillCard is the skill's card of an agent page.
func (a *app) agentSkillCard(in integration) {
	c := ui.Current()
	t := curTheme(c)
	k := tok(t)
	ag := promptAgents[in.Slug]
	env := a.promptEnvOf()
	files := agentSkillFiles(in.Slug, env)
	name := ag.Name
	if ag.Client == "" {
		name = i18n.T("your agent")
	}
	dir, perr := a.cachedSkillTarget(in.Slug)
	canInstall := ag.Client != "" && perr == nil
	card().Children(func() {
		ui.Column().Style(s.Gap(px(t, sp1))).Children(func() {
			ui.Row().Style(s.Gap(px(t, sp1)), s.Align(s.Center)).Children(func() {
				sectionHeading(i18n.T("Agent skill"))
				infoTip(skillWhere(in.Slug))
			})
			caption(i18n.T("A skill (SKILL.md and a tool reference) that tells %s, in every new chat, what AudioSmith does and how to use it: its pages and tools, your voices, long jobs, recipes and manners. The setup prompt installs it; you can also do it here.", name)).Style(s.Wrap(true))
		})
		ui.Row().Style(s.Gap(px(t, sp2)), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if canInstall {
				l := i18n.T("Install skill")
				secondaryIconButton(icons.DownloadMinimalistic, l).Label(l).OnClick(func() {
					defer a.bump()
					a.skillAskSlug = in.Slug
					a.skillAsk = true
				})
			}
			save := i18n.T("Save skill")
			secondaryIconButton(icons.Export, save).Label(save).OnClick(func() {
				defer a.bump()
				// A ZIP of the skill's folder: what claude.ai and Claude
				// Desktop upload, and what any agent's skills folder unzips.
				if data, err := agentSkillZip(in.Slug, env); err != nil {
					a.toastWarn(i18n.T("Could not save: %v", err))
				} else {
					a.saveBlock(integBlock{Code: string(data), File: skillName + "-skill.zip"})
				}
			})
			cp := i18n.T("Copy skill")
			ghostIconButton(icons.Copy, cp).Label(cp).OnClick(func() {
				defer a.bump()
				c.WriteClipboard(agentSkillText(in.Slug, env))
				a.toast(i18n.T("Copied"))
			})
		})
		if canInstall {
			displayDir := a.cachedSkillDir(in.Slug)
			switch skillState(dir, files) {
			case "same":
				ui.Row().Key("integ-skill-state").Style(s.Gap(px(t, 6)), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.CheckCircle.Linear).Style(s.Width(px(t, 14)), s.Height(px(t, 14)), s.TextColor(k.Success), s.NoShrink(true))
					truncText(i18n.T("Installed: %s", displayDir+"/")).Style(s.FontSize(px(t, fsCaption)), s.TextColor(k.Text2))
				})
			case "differs":
				caption(i18n.T("%s holds another version (your voices or settings changed since): install again to update it.", displayDir+"/")).Style(s.Wrap(true))
			}
		}
	})
}

// skillAskDialog mounts the agent skill install confirmation persistently
// from shell.go so bumps never replay modal enter motion.
func (a *app) skillAskDialog() {
	dialogFrameDynamic("skill-dialog", usePtr(a, &a.skillAsk), func() (string, string) {
		slug := a.skillAskSlug
		ag := promptAgents[slug]
		if !a.skillAsk || ag.Client == "" {
			return "", ""
		}
		return i18n.T("Install the skill for %s?", ag.Name), a.cachedSkillDir(slug) + "/"
	}, func(t *ui.Theme) float32 { return px(t, 480) }, func() {
		slug := a.skillAskSlug
		ag := promptAgents[slug]
		dir, perr := a.cachedSkillTarget(slug)
		if !a.skillAsk || ag.Client == "" || perr != nil {
			return
		}
		files := agentSkillFiles(slug, a.promptEnvOf())
		ui.Text(i18n.T("AudioSmith writes the skill to %s (SKILL.md and %s). %s reads it in every new chat; it holds no API key.", a.cachedSkillDir(slug)+"/", skillRefPath, ag.Name))
		switch skillState(dir, files) {
		case "differs":
			caption(i18n.T("Different files are there: each is kept beside it as a backup (SKILL.md.bak-…).")).Style(s.Wrap(true))
		case "same":
			caption(i18n.T("This skill is already installed: nothing changes.")).Style(s.Wrap(true))
		}
	}, func() {
		slug := a.skillAskSlug
		ag := promptAgents[slug]
		dir, perr := a.cachedSkillTarget(slug)
		if !a.skillAsk || ag.Client == "" || perr != nil {
			return
		}
		ui.Box().Style(s.Grow(1))
		ghostButton(i18n.T("Cancel")).OnClick(func() {
			defer a.bump()
			a.skillAsk = false
		})
		primaryButton(i18n.T("Install")).OnClick(func() {
			a.skillAsk = false
			files := agentSkillFiles(slug, a.promptEnvOf())
			if _, err := installSkill(dir, files); err != nil {
				a.toastWarn(i18n.T("Could not save: %v", err))
				return
			}
			a.toast(i18n.T("Skill installed: start a new chat in %s", ag.Name))
			a.refreshIntegStatus(true)
			a.bump()
		})
	})
}
