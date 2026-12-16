package workbench

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

const pullRequestAgentReview = "agentReview"

type githubAgentReviewDraft struct {
	skillGen                                                uint64
	preferencesBusy                                         bool
	skillCancel                                             context.CancelFunc
	preferredAgent, preferredPlugin, preferredSkill, notice string
	followUp                                                bool
	initial, repeat                                         githubReviewInstructions
	session                                                 string
	skills                                                  []agents.ComposerSuggestion
	skill                                                   *agents.ComposerSuggestion
	loading, queried, failed                                bool
}

type githubReviewInstructions struct {
	prompt, reply ui.Field
}

func newGitHubAgentReview(lang i18n.Language) *githubAgentReviewDraft {
	d := &githubAgentReviewDraft{}
	d.initial.prompt.SetText(i18n.Shared(lang, "desktop.github.agentReview.initialPrompt"))
	d.initial.reply.SetText(i18n.Shared(lang, "desktop.github.agentReview.initialReply"))
	d.repeat.prompt.SetText(i18n.Shared(lang, "desktop.github.agentReview.repeatPrompt"))
	d.repeat.reply.SetText(i18n.Shared(lang, "desktop.github.agentReview.repeatReply"))
	return d
}

func (d *githubAgentReviewDraft) instructions() *githubReviewInstructions {
	if d.followUp {
		return &d.repeat
	}
	return &d.initial
}

func reviewExcerpt(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "…"
}

type reviewText struct {
	strings.Builder
	partial bool
}

func (b *reviewText) clip(s string, n int) string {
	if len(s) > n {
		b.partial = true
	}
	return reviewExcerpt(s, n)
}

func (pr *pullRequestTab) reviewReady() bool {
	r := pr.history
	return r != nil && r.current(pr) && r.cancel == nil && !r.mismatch && pr.filesCancel == nil && pr.filesLoaded
}

func githubReviewContext(pr *pullRequestTab) (string, bool) {
	d := pr.detail
	b := reviewText{partial: pr.filesErr != "" || pr.checksErr != "" || pr.threadsErr != "" || !pr.checksLoaded ||
		d.CommentsCount > uint64(len(pr.comments)) || (d.ChangedFiles != nil && *d.ChangedFiles > uint64(len(pr.files)))}
	fmt.Fprintf(&b, "%s/%s #%d %s\n%s\n%s → %s\n", pr.repo.Owner, pr.repo.Name, d.Number, b.clip(d.Title, 512), d.URL, d.HeadRef, d.BaseRef)
	if r := pr.history; r != nil && r.current(pr) && !r.mismatch && !r.failed && r.cancel == nil {
		b.partial = b.partial || r.partial
		for _, row := range r.rows {
			fmt.Fprintln(&b, row)
		}
	} else {
		b.partial = true
		fmt.Fprintln(&b, reviewHead(pr))
	}
	fmt.Fprintln(&b, b.clip(d.Body, 3072))
	start := b.Len()
	for i := len(pr.threads) - 1; i >= 0; i-- {
		if b.Len()-start >= 4096 {
			b.partial = true
			break
		}
		r := pr.threads[i]
		fmt.Fprintf(&b, "@%s %s", r.Author.Login, r.Path)
		if r.Line != nil {
			fmt.Fprintf(&b, ":%d", *r.Line)
		}
		fmt.Fprintf(&b, " %s\n", b.clip(r.Body, 1024))
	}
	for i := len(pr.comments) - 1; i >= 0; i-- {
		if b.Len()-start >= 8192 {
			b.partial = true
			break
		}
		c := pr.comments[i]
		fmt.Fprintf(&b, "@%s %s\n", c.Author.Login, b.clip(c.Body, 1024))
	}
	for _, check := range pr.checks {
		if b.Len()-start >= 12288 {
			b.partial = true
			break
		}
		status := check.Status
		if check.Conclusion != nil {
			status = *check.Conclusion
		}
		fmt.Fprintf(&b, "%s: %s\n", check.Name, status)
	}
	for _, f := range pr.files {
		if b.Len() >= 49152 {
			b.partial = true
			break
		}
		fmt.Fprintf(&b, "%s %s +%d -%d\n", f.Status, f.Path, f.Additions, f.Deletions)
		if f.Patch != nil {
			fmt.Fprintln(&b, b.clip(*f.Patch, 4096))
		} else {
			b.partial = true
		}
	}
	text := b.clip(b.String(), 49152)
	return text, b.partial
}
