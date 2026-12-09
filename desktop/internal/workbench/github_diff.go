package workbench

import (
	"context"
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// openPullRequestDiff opens the remote snapshot in the same read-only editor
// used for saved diffs. Its synthetic commit identity prevents working-tree
// staging, rollback, editing or saving, even when a local file has the same path.
func (a *App) openPullRequestDiff(p *project, pr *pullRequestTab, file githubapi.PullRequestFile) {
	if pr.detail == nil || pr.repo == nil || pr.diffCancel != nil || !pullRequestHasPatch(file) {
		return
	}
	kernel, ok := a.kernel.(interface {
		GitParsePatch(context.Context, string, string) ([]core.GitDiffFile, error)
	})
	if !ok {
		return
	}
	a.performed("github.pullRequest.diff", surfaceButton)
	root, gen := pr.root, pr.detailGen
	key := "github:" + pr.repo.Owner + "/" + pr.repo.Name + "#" + strconv.FormatUint(pr.selected, 10)
	if pr.detail.HeadSHA != nil {
		key += ":" + *pr.detail.HeadSHA
	}
	if existing := p.diffs.showing(root, key, file.Path); existing != nil {
		a.selectDiff(p, existing.id)
		return
	}
	before, after := pr.detail.BaseRef, pr.detail.HeadRef
	title := i18n.SharedFormat(a.language(), "desktop.github.diff.title", map[string]string{"number": strconv.FormatUint(pr.selected, 10), "path": file.Path})
	hunk := *file.Patch
	pr.diffErr = ""
	pr.diffCancel = a.background(p, githubReadTimeout, func(ctx context.Context) func(*App) {
		// GitHub supplies hunk text, while git.parsePatch takes a complete
		// envelope. Use a fixed synthetic path, never interpolate remote paths
		// into Git syntax. Core alone validates and parses the hunk/line data.
		patch := "diff --git a/github-pr-file b/github-pr-file\n--- a/github-pr-file\n+++ b/github-pr-file\n" + hunk + "\n"
		parsed, err := kernel.GitParsePatch(ctx, root, patch)
		if err == nil && len(parsed) != 1 {
			err = errors.New("GitHub patch did not contain one file")
		}
		a.githubOperationFailedIn(ctx, "github_pull_request_diff", err)
		return func(a *App) {
			if !pr.open || pr.detailGen != gen {
				return
			}
			pr.diffCancel = nil
			if err != nil {
				pr.diffErr = i18n.Shared(a.language(), "desktop.github.diff.unavailable")
				return
			}
			parsed[0].Path, parsed[0].Status = file.Path, file.Status
			source := &savedSource{title: title, before: before, after: after, files: parsed}
			a.showDiff(p, root, key, core.GitChange{Path: file.Path, Status: file.Status}, nil, diffOrigin{saved: source})
		}
	})
}

func pullRequestHasPatch(file githubapi.PullRequestFile) bool {
	return file.Patch != nil && *file.Patch != ""
}
