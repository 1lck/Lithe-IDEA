package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
)

// A read belongs to one detail snapshot. Pointer identity also distinguishes
// retries of the same revision, including callbacks already queued on the UI.
type githubReviewRead struct {
	cancel                    context.CancelFunc
	repo                      core.GitHubRepo
	number                    uint64
	generation                int
	head, login               string
	failed, mismatch, partial bool
	rows                      []string
}

type githubReviewHistory struct {
	Viewer, HeadSHA, BaseSHA, ReviewStatus, LastReviewSHA string
	Partial                                               bool
	Reviews                                               []struct {
		ID                                       json.RawMessage
		State, SubmittedAt, CommitSHA, Body, URL string
	}
	Threads []struct {
		ID                     json.RawMessage
		Path                   string
		Line                   *uint64
		IsResolved, IsOutdated bool
		Comments               struct {
			Nodes []struct {
				Author    githubapi.User
				Body, URL string
			}
		}
	}
}

func reviewHead(pr *pullRequestTab) string {
	if pr.detail != nil && pr.detail.HeadSHA != nil {
		return *pr.detail.HeadSHA
	}
	return ""
}

func (r *githubReviewRead) current(pr *pullRequestTab) bool {
	return pr.history == r && pr.open && pr.tab == pullRequestAgentReview && pr.repo != nil &&
		sameGitHubRepository(*pr.repo, r.repo) && pr.detailGen == r.generation && pr.selected == r.number &&
		pr.detail != nil && pr.detail.Number == r.number && reviewHead(pr) == r.head
}

func (pr *pullRequestTab) resetReviewHistory() {
	if r := pr.history; r != nil && r.cancel != nil {
		r.cancel()
	}
	pr.history = nil
	if d := pr.agentReview; d != nil && d.loading {
		d.selectSession(d.session)
	}
}

func (a *App) loadReviewHistory(p *project, pr *pullRequestTab) {
	if !pr.open || pr.tab != pullRequestAgentReview || pr.repo == nil || pr.detail == nil || pr.detail.Number != pr.selected {
		return
	}
	pr.resetReviewHistory()
	repo, number := *pr.repo, pr.selected
	r := &githubReviewRead{repo: repo, number: number, generation: pr.detailGen, head: reviewHead(pr), login: a.githubAccountSnapshot().login}
	pr.history = r
	client, token := a.githubAPI(), a.githubToken()
	if client == nil || token == "" {
		r.failed = true
		return
	}
	r.cancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		raw, err := client.Do(ctx, core.GitHubRequest{Operation: "pullRequestReviewHistory", Repository: &repo, PullNumber: number}, token)
		var h githubReviewHistory
		if err == nil {
			err = json.Unmarshal(raw, &h)
		}
		failed := err != nil || h.Viewer == "" || h.HeadSHA == "" || (r.login != "" && !strings.EqualFold(r.login, h.Viewer))
		mismatch := !failed && r.head != "" && r.head != h.HeadSHA
		var rows []string
		var partial bool
		if !failed && !mismatch {
			rows, partial = h.render()
		}
		return func(a *App) {
			if !r.current(pr) {
				return
			}
			r.cancel = nil
			if token != a.githubToken() {
				r.failed = true
				return
			}
			r.failed, r.mismatch, r.rows, r.partial = failed, mismatch, rows, partial
		}
	})
}

// Keep a separate budget for discussion so a long PR description or patch
// cannot crowd out previous findings. Newest submitted reviews come first.
func (h *githubReviewHistory) render() ([]string, bool) {
	b := reviewText{partial: h.Partial || h.BaseSHA == "" || h.Reviews == nil || h.Threads == nil}
	var rows []string
	add := func(line string) bool {
		line = b.clip(line, 2048)
		if b.Len()+len(line)+1 > 16384 {
			b.partial = true
			return false
		}
		rows = append(rows, line)
		b.WriteString(line)
		b.WriteByte('\n')
		return true
	}
	add(fmt.Sprintf("viewer=@%s status=%s\nbaseSha=%s\nheadSha=%s\nlastReviewSha=%s\nreviews=%d threads=%d", h.Viewer, h.ReviewStatus, h.BaseSHA, h.HeadSHA, h.LastReviewSHA, len(h.Reviews), len(h.Threads)))
	for i := len(h.Reviews) - 1; i >= 0; i-- {
		v := h.Reviews[i]
		if b.Len() >= 8192 && len(h.Threads) > 0 {
			b.partial = true
			break
		}
		if !add(fmt.Sprintf("review %s · %s · %s · commitSha=%s\n%s\n%s", v.ID, v.State, v.SubmittedAt, v.CommitSHA, v.URL, v.Body)) {
			break
		}
	}
	for _, t := range h.Threads {
		location := t.Path
		if t.Line != nil {
			location += fmt.Sprintf(":%d", *t.Line)
		}
		if !add(fmt.Sprintf("thread %s · %s · resolved=%t outdated=%t", t.ID, location, t.IsResolved, t.IsOutdated)) {
			break
		}
		if t.Comments.Nodes == nil {
			b.partial = true
		}
		for _, c := range t.Comments.Nodes {
			if !add(fmt.Sprintf("@%s · %s\n%s", c.Author.Login, c.URL, c.Body)) {
				return rows, true
			}
		}
	}
	return rows, b.partial
}
