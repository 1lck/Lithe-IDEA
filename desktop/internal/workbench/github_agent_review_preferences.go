package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/atomicfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// Never serialize the draft, session, skill insertion text or PR data.
type githubReviewPreferences struct {
	InitialPrompt, InitialReply, RepeatPrompt, RepeatReply string
	Plugin, Agent, Skill                                   string
}

func reviewPreferenceName(repo *core.GitHubRepo) string {
	if repo == nil {
		return "global.json"
	}
	return fmt.Sprintf("%x.json", sha256.Sum256([]byte(strings.ToLower(repo.Owner+"/"+repo.Name))))
}

var reviewSecret = regexp.MustCompile(`(?i)github_pat_|gh[pousr]_[a-z0-9]+|sk-[a-z0-9_-]{12,}|-----BEGIN [^\n]*PRIVATE KEY|bearer\s+\S+|(?:password|token|api[_-]?key|secret)\s*["']?\s*[:=]\s*\S+|https?://[^/\s]+:[^/\s]+@`)

func (v githubReviewPreferences) safe(token, session string) bool {
	for _, s := range []string{v.InitialPrompt, v.InitialReply, v.RepeatPrompt, v.RepeatReply, v.Agent, v.Plugin, v.Skill} {
		if len(s) > 32768 || reviewSecret.MatchString(s) || (token != "" && strings.Contains(s, token)) || (session != "" && (s == session || len(session) >= 8 && strings.Contains(s, session))) {
			return false
		}
	}
	return strings.TrimSpace(v.InitialPrompt) != "" && strings.TrimSpace(v.RepeatPrompt) != ""
}

func (d *githubAgentReviewDraft) matchesAgent(c *agentConversation) bool {
	return d.preferredAgent != "" && d.preferredAgent == c.agent.AgentID && d.preferredPlugin == c.agent.PluginID
}

func (d *githubAgentReviewDraft) preferences(c *agentConversation) githubReviewPreferences {
	v := githubReviewPreferences{InitialPrompt: d.initial.prompt.Text(), InitialReply: d.initial.reply.Text(), RepeatPrompt: d.repeat.prompt.Text(), RepeatReply: d.repeat.reply.Text()}
	if c != nil {
		v.Plugin, v.Agent = c.agent.PluginID, c.agent.AgentID
		if d.skill != nil {
			v.Skill = d.skill.Name
		} else if !d.queried && d.matchesAgent(c) {
			v.Skill = d.preferredSkill
		}
	}
	return v
}

func (d *githubAgentReviewDraft) restore(v githubReviewPreferences) {
	d.initial.prompt.SetText(v.InitialPrompt)
	d.initial.reply.SetText(v.InitialReply)
	d.repeat.prompt.SetText(v.RepeatPrompt)
	d.repeat.reply.SetText(v.RepeatReply)
	d.preferredPlugin, d.preferredAgent, d.preferredSkill = v.Plugin, v.Agent, v.Skill
	d.selectSession("")
}

func (a *App) reviewPreferences(d *githubAgentReviewDraft, repo *core.GitHubRepo, save bool) {
	if d.preferencesBusy || d.loading {
		return
	}
	var c *agentConversation
	if d.session != "" {
		c = a.agentsView.conversation(d.session)
	}
	before, session, token := d.preferences(c), d.session, a.githubToken()
	if save && !before.safe(token, session) {
		d.notice = i18n.Shared(a.language(), "desktop.github.agentReview.unsafe")
		return
	}
	key := reviewPreferenceName(repo)
	loadingNotice := i18n.Shared(a.language(), "desktop.github.agentReview.restoring")
	if save {
		loadingNotice = i18n.Shared(a.language(), "desktop.github.agentReview.saving")
	}
	d.preferencesBusy = true
	d.notice = loadingNotice
	ioHook := a.reviewPrefsIO
	a.background(nil, githubReadTimeout, func(ctx context.Context) func(*App) {
		v := before
		dir, err := a.agentDataDirectory("github-agent-review")
		path := filepath.Join(dir, key)
		if err == nil && save {
			var data []byte
			data, err = json.Marshal(v)
			if err == nil {
				if ioHook != nil {
					_, err = ioHook(ctx, dir, path, true, data)
				} else {
					err = os.MkdirAll(dir, 0700)
					if err == nil {
						err = atomicfile.Write(path, data, 0600)
					}
				}
			}
		} else if err == nil {
			var data []byte
			if ioHook != nil {
				data, err = ioHook(ctx, dir, path, false, nil)
			} else {
				data, err = os.ReadFile(path)
			}
			v = githubReviewPreferences{}
			if err == nil {
				err = json.Unmarshal(data, &v)
			}
			if err == nil && !v.safe(token, session) {
				err = errors.New("invalid review preferences")
			}
		}
		if err != nil {
			a.backgroundFailedIn(ctx, "github_review_preferences", documentLogError(err))
		}
		return func(a *App) {
			d.preferencesBusy = false
			if !save && (d.session != session || d.preferences(c) != before) {
				if d.notice == loadingNotice {
					d.notice = ""
				}
				return
			}
			if err != nil || token != a.githubToken() {
				d.notice = i18n.Shared(a.language(), "desktop.github.agentReview.preferenceError")
				return
			}
			if save {
				d.notice = i18n.Shared(a.language(), "desktop.github.agentReview.saved")
				return
			}
			d.restore(v)
			d.notice = i18n.Shared(a.language(), "desktop.github.agentReview.restored")
		}
	})
}

func (a *App) drawReviewPreferences(pr *pullRequestTab, d *githubAgentReviewDraft) {
	lang := a.language()
	ui.Paragraph(i18n.Shared(lang, "desktop.github.agentReview.storage"), 4).Color(a.colors.Subtle)
	for n, scope := range []*core.GitHubRepo{nil, pr.repo} {
		label := i18n.Shared(lang, "desktop.github.agentReview.global")
		if scope != nil {
			label = githubRepositoryName(*scope)
		}
		ui.KeyInt(n + 10)
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text(label).Ellipsis().Shrink(1).MinWidth(0)
			ui.Spacer()
			if ui.Button(i18n.Shared(lang, "desktop.github.agentReview.save")).Outline().Disabled(d.loading || d.preferencesBusy).Clicked() {
				ui.After(func() { a.reviewPreferences(d, scope, true) })
			}
			if ui.Button(i18n.Shared(lang, "desktop.github.agentReview.restore")).Outline().Disabled(d.loading || d.preferencesBusy).Clicked() {
				ui.After(func() { a.reviewPreferences(d, scope, false) })
			}
		})
	}
	if d.notice != "" {
		ui.Paragraph(d.notice, 3)
	}
}
