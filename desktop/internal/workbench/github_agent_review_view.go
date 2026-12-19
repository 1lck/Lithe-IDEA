package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawGitHubAgentReview(p *project, pr *pullRequestTab) {
	lang := a.language()
	if pr.agentReview == nil {
		pr.agentReview = newGitHubAgentReview(lang)
	}
	d := pr.agentReview
	login := a.githubAccountSnapshot().login
	if r := pr.history; r == nil || !r.current(pr) || r.login != login {
		a.loadReviewHistory(p, pr)
	}
	ui.Scroll().Scrollbars().FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column().FillWidth().Pad(12).Gap(8).Children(func() {
			labels := []string{i18n.Shared(lang, "desktop.github.agentReview.initial"), i18n.Shared(lang, "desktop.github.agentReview.repeat")}
			round := 0
			if d.followUp {
				round = 1
			}
			ui.Part("round")
			ui.Row().FillWidth().Children(func() {
				a.toolTabsWith(round, labels, func(index int) {
					if !d.preferencesBusy {
						d.followUp = index == 1
					}
				})
			})
			i := d.instructions()
			prompt := i18n.Shared(lang, "desktop.github.agentReview.prompt")
			reply := i18n.Shared(lang, "desktop.github.agentReview.reply")
			ui.Text(prompt)
			ui.KeyInt(round)
			ui.TextArea(&i.prompt, prompt, prompt).FillWidth().Height(88).Disabled(d.preferencesBusy)
			ui.Text(reply)
			ui.KeyInt(round + 2)
			ui.TextArea(&i.reply, reply, reply).FillWidth().Height(72).Disabled(d.preferencesBusy)
			ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.hint"), 4).Color(a.colors.Subtle)
			a.drawReviewPreferences(pr, d)
			a.drawReviewHistoryStatus(p, pr, d)
			a.drawReviewTarget(p, pr, d)
			if r := pr.history; r != nil && r.current(pr) {
				for _, row := range r.rows {
					ui.Paragraph(row, 100).Color(a.colors.Subtle)
				}
			}
		})
	})
}

func (a *App) drawReviewTarget(p *project, pr *pullRequestTab, d *githubAgentReviewDraft) {
	lang := a.language()
	var sessions []string
	names := map[string]string{}
	for _, c := range a.agentsView.conversations {
		if t := c.transcript; t != nil && t.Live() && t.Session != "" {
			sessions = append(sessions, t.Session)
			names[t.Session] = c.agent.DisplayName + " · " + agentConversationTitle(c)
		}
	}
	if len(sessions) == 0 || p.safeMode() || p.remote != nil || a.agentKernel == nil {
		ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.start"), 3)
		return
	}
	if _, ok := names[d.session]; !ok {
		if d.preferencesBusy {
			return
		}
		target := sessions[0]
		for _, id := range sessions {
			if d.matchesAgent(a.agentsView.conversation(id)) {
				target = id
				break
			}
		}
		d.selectSession(target)
	}
	session := d.session
	if ui.Select(&session, sessions, func(id string) string { return names[id] }).Label(i18n.Shared(lang, "desktop.github.agentReview.session")).FillWidth().Disabled(d.preferencesBusy).Changed() {
		if !d.preferencesBusy && session != d.session {
			d.selectSession(session)
			ui.Canvas().RequestFrame()
		}
	}
	c := a.agentsView.conversation(d.session)
	if model := c.transcript.Setting("model"); model != nil && len(model.Options) > 0 {
		value := c.shownValue(model)
		var values []string
		labels := map[string]string{}
		for _, option := range model.Options {
			values = append(values, option.Value)
			labels[option.Value] = agentValueName(option)
		}
		if ui.Select(&value, values, func(id string) string { return labels[id] }).Label(agentSettingHeading(lang, model)).FillWidth().Disabled(c.busy || d.preferencesBusy).Changed() {
			if a.project == p && pr.open && !c.busy && !d.preferencesBusy {
				a.setAgentOption(p, c, model.ID, value)
				ui.Canvas().RequestFrame()
			}
		}
	} else if agentDockHasSettings(c.transcript) {
		ui.Row().FillWidth().Children(func() { a.agentSettingsPills(p, c, true, 320) })
	}
	a.drawReviewSkills(p, pr, d)
	if !d.canStage(c) && !d.loading && !d.preferencesBusy {
		ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.busy"), 3).Color(a.colors.Subtle)
	}
	if ui.Button(i18n.Shared(lang, "desktop.github.agentReview.stage")).Primary().Disabled(!d.canStage(c) || !pr.reviewReady()).Clicked() {
		ui.After(func() {
			if a.project == p && !p.safeMode() && p.remote == nil && pr.history != nil && pr.history.login == a.githubAccountSnapshot().login && a.agentsView.conversation(d.session) == c && d.stage(c, lang, pr) {
				a.openAgentTab(p, c)
			}
		})
	}
}

func (a *App) drawReviewSkills(p *project, pr *pullRequestTab, d *githubAgentReviewDraft) {
	lang := a.language()
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		if ui.Button(i18n.Shared(lang, "desktop.github.agentReview.loadSkills")).Outline().Disabled(d.loading || d.preferencesBusy).Clicked() {
			ui.After(func() { a.loadReviewSkills(p, pr, d) })
		}
		switch {
		case d.loading:
			ui.Text(i18n.Shared(lang, "desktop.github.loading"))
		case d.failed:
			ui.Text(i18n.Shared(lang, "desktop.github.agentReview.error")).Color(a.theme.Danger)
		case d.queried && len(d.skills) == 0:
			ui.Text(i18n.Shared(lang, "desktop.github.agentReview.empty"))
		case len(d.skills) > 0:
			selected := 0
			for i := range d.skills {
				if d.skill == &d.skills[i] {
					selected = i + 1
				}
			}
			if ui.Select(&selected, indexRange(len(d.skills)+1), func(i int) string {
				if i == 0 {
					return i18n.Shared(lang, "desktop.github.agentReview.none")
				}
				return d.skills[i-1].Name
			}).Label(i18n.Shared(lang, "desktop.github.agentReview.skill")).Grow(1).Disabled(d.loading || d.preferencesBusy).Changed() {
				if !d.loading && !d.preferencesBusy {
					d.skill = nil
					d.preferredSkill = ""
					if selected > 0 && selected <= len(d.skills) {
						d.skill = &d.skills[selected-1]
					}
					ui.Canvas().RequestFrame()
				}
			}
		}
	})
}

func (a *App) drawReviewHistoryStatus(p *project, pr *pullRequestTab, d *githubAgentReviewDraft) {
	lang := a.language()
	ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.context"), 6).Color(a.colors.Subtle)
	r := pr.history
	switch {
	case r == nil || r.cancel != nil || !r.current(pr):
		ui.Text(i18n.Shared(lang, "desktop.github.loading"))
	case r.mismatch:
		ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.mismatch"), 3).Color(a.theme.Danger)
	case r.failed:
		ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.historyError"), 3).Color(a.theme.Danger)
	}
	retryBusy := pr.mergePending || pr.busy || pr.replyPending || d.preferencesBusy
	if r != nil && (r.failed || r.mismatch) && ui.Button(i18n.Shared(lang, "desktop.github.agentReview.retry")).Outline().Disabled(retryBusy).Clicked() {
		ui.After(func() {
			if a.project == p && pr.open && pr.agentReview == d && !pr.mergePending && !pr.busy && !pr.replyPending && !d.preferencesBusy {
				a.loadPullRequestDetail(p, pr)
			}
		})
	}
	if pr.reviewReady() {
		if _, partial := githubReviewContext(pr); partial {
			ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.partial"), 3).Color(a.theme.Danger)
		}
	}
}
