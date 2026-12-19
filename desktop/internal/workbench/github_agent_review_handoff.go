package workbench

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func (d *githubAgentReviewDraft) selectSession(session string) {
	if d.skillCancel != nil {
		d.skillCancel()
		d.skillCancel = nil
	}
	d.skillGen++
	d.session = session
	d.skills, d.skill = nil, nil
	d.loading, d.queried, d.failed = false, false, false
}

func (a *App) loadReviewSkills(p *project, pr *pullRequestTab, d *githubAgentReviewDraft) {
	kernel, session := a.agentKernel, d.session
	if kernel == nil || session == "" || d.loading || d.preferencesBusy {
		return
	}
	d.skillGen++
	gen := d.skillGen
	d.loading = true
	const trigger = "¥"
	d.skillCancel = a.background(p, kernelCallTimeout, func(ctx context.Context) func(*App) {
		result, err := kernel.ComposerSuggest(ctx, agents.ComposerSuggestRequest{
			Session: session, Text: trigger, Cursor: len(trigger), Limit: 50,
		})
		return func(a *App) {
			if !pr.open || pr.agentReview != d || d.skillGen != gen || d.session != session {
				return
			}
			d.skillCancel = nil
			d.loading, d.queried, d.failed = false, true, err != nil
			d.skills, d.skill = nil, nil
			for _, item := range result.Items {
				if err == nil && item.Kind == "skill" && item.InsertText != "" {
					d.skills = append(d.skills, item)
				}
			}
			if c := a.agentsView.conversation(session); c != nil && d.matchesAgent(c) && d.preferredSkill != "" {
				for i := range d.skills {
					if d.skills[i].Name == d.preferredSkill {
						d.skill = &d.skills[i]
						break
					}
				}
			}
		}
	})
}

func (d *githubAgentReviewDraft) canStage(c *agentConversation) bool {
	return c != nil && c.transcript != nil && d.session != "" && c.transcript.Session == d.session &&
		c.transcript.Live() && c.transcript.CanPrompt && c.transcript.ReadyForPrompt() && !c.busy &&
		c.prompt == "" && len(c.references) == 0 && len(c.attachments) == 0 && c.pasting == 0 &&
		len(c.composer.pendingFiles) == 0 && !d.loading && !d.preferencesBusy && strings.TrimSpace(d.instructions().prompt.Text()) != ""
}

// Stage an editable draft only. Sending and GitHub publication are separate user actions.
func (d *githubAgentReviewDraft) stage(c *agentConversation, lang i18n.Language, pr *pullRequestTab) bool {
	if !d.canStage(c) || pr.agentReview != d || !pr.reviewReady() {
		return false
	}
	i := d.instructions()
	data, partial := githubReviewContext(pr)
	warning := i18n.Shared(lang, "desktop.github.agentReview.context")
	if pr.history.failed {
		warning = i18n.Shared(lang, "desktop.github.agentReview.historyError") + "\n" + warning
	}
	if partial {
		warning = i18n.Shared(lang, "desktop.github.agentReview.partial") + "\n" + warning
	}
	message := strings.Join([]string{strings.TrimSpace(i.prompt.Text()), i18n.Shared(lang, "desktop.github.agentReview.reply"),
		strings.TrimSpace(i.reply.Text()), warning, data}, "\n\n")
	if s := d.skill; s != nil {
		message = s.InsertText + "\n" + message
		c.references = []agents.ComposerReference{{Kind: s.Kind, ID: s.ID, Name: s.Name}}
	}
	c.prompt = message
	return true
}
