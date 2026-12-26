package repo

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"alma-herdr/core"
)

type pullRequest struct {
	core.PullRequest
	found bool
	head  string // the commit the branch stood at on the remote
	at    time.Time
}

// keep is how long the answer holds.
func (p pullRequest) keep() time.Duration {
	switch {
	case !p.found:
		return 10 * time.Minute
	case p.State == core.PRMerged:
		return time.Hour
	case p.State != core.PROpen:
		return 10 * time.Minute
	case p.Checks == core.ChecksPending:
		return 30 * time.Second
	}
	return time.Minute
}

var (
	ghAuth = regexp.MustCompile(`(?i)gh auth login|not logged in|authentication`)
	ghNone = regexp.MustCompile(`(?i)no pull requests found|could not determine|not a git repository|none of the git remotes|no git remotes`)
)

// PullRequest is the pull request that branch of the repository of f, read from
// dir, is on. A merged or closed one counts only while the branch still stands
// where it did then: a branch that lives on is about something else by now.
func (r *Repos) PullRequest(ctx context.Context, dir string, f Folder, branch string) (core.PullRequest, bool) {
	if branch == "" || f.Base == "origin/"+branch {
		return core.PullRequest{}, false
	}
	key := f.Common + "\x00" + branch
	r.mu.Lock()
	pr, known := r.prs[key]
	down := time.Now().Before(r.ghDown)
	r.mu.Unlock()
	if (!known || time.Since(pr.at) >= pr.keep()) && !down {
		next, err := r.lookUp(ctx, dir, branch)
		if err == nil {
			pr = next
		}
		pr.at = time.Now() // the last answer stays through a passing failure
		r.mu.Lock()
		r.prs[key] = pr
		r.mu.Unlock()
	}
	if !pr.found {
		return core.PullRequest{}, false
	}
	if pr.State != core.PROpen && pr.head != "" {
		if at, err := git(ctx, dir, "rev-parse", "--verify", "-q", "refs/heads/"+branch); err == nil && strings.TrimSpace(at) != pr.head {
			return core.PullRequest{}, false
		}
	}
	return pr.PullRequest, true
}

func (r *Repos) lookUp(ctx context.Context, dir, branch string) (pullRequest, error) {
	out, err := run(ctx, dir, "gh", "pr", "view", branch, "--json",
		"number,url,title,state,isDraft,headRefName,headRefOid,baseRefName,isCrossRepository,mergeable,statusCheckRollup")
	if err != nil {
		said := stderrOf(err)
		switch {
		case errors.Is(err, errMissing), ghAuth.MatchString(said):
			r.mu.Lock()
			r.ghDown = time.Now().Add(5 * time.Minute)
			r.mu.Unlock()
		case ghNone.MatchString(said):
			return pullRequest{}, nil
		}
		return pullRequest{}, err
	}
	return parsePullRequest([]byte(out), branch)
}

func parsePullRequest(raw []byte, branch string) (pullRequest, error) {
	var d struct {
		Number            int
		URL, Title, State string
		IsDraft           bool
		HeadRefName       string
		HeadRefOid        string
		BaseRefName       string
		IsCrossRepository bool
		StatusCheckRollup []struct{ State, Status, Conclusion string }
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return pullRequest{}, err
	}
	// gh also finds someone else's branch of the same name in a fork.
	if d.Number <= 0 || !strings.HasPrefix(d.URL, "https://") || d.IsCrossRepository || d.HeadRefName != branch {
		return pullRequest{}, nil
	}
	pr := pullRequest{found: true, head: d.HeadRefOid, PullRequest: core.PullRequest{
		Number: d.Number, URL: d.URL, Title: d.Title, State: d.State, Draft: d.IsDraft, Branch: branch, Base: d.BaseRefName,
	}}
	for _, c := range d.StatusCheckRollup {
		pr.Checks = worse(pr.Checks, checkState(c.State, c.Status, c.Conclusion))
	}
	return pr, nil
}

// checkState reads one check: a check run has a status, a commit status a state.
func checkState(state, status, conclusion string) string {
	if status == "" {
		switch state {
		case "SUCCESS":
			return core.ChecksPassed
		case "PENDING", "EXPECTED":
			return core.ChecksPending
		}
		return core.ChecksFailed
	}
	if status != "COMPLETED" {
		return core.ChecksPending
	}
	switch conclusion {
	case "SUCCESS", "NEUTRAL", "SKIPPED":
		return core.ChecksPassed
	}
	return core.ChecksFailed
}

func worse(a, b string) string {
	for _, s := range []string{core.ChecksFailed, core.ChecksPending, core.ChecksPassed} {
		if a == s || b == s {
			return s
		}
	}
	return ""
}
