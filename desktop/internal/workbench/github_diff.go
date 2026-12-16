package workbench

import (
	"context"
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

type pullRequestPatchParser interface {
	GitParsePatch(context.Context, string, string) ([]core.GitDiffFile, error)
}

func parsePullRequestPatch(ctx context.Context, kernel pullRequestPatchParser, root string, file githubapi.PullRequestFile) (*core.GitDiffFile, error) {
	// GitHub supplies hunks. Give Core a complete envelope without interpolating
	// remote paths into Git syntax. Neither view needs a checkout of either ref.
	patch := "diff --git a/github-pr-file b/github-pr-file\n--- a/github-pr-file\n+++ b/github-pr-file\n" + *file.Patch + "\n"
	parsed, err := kernel.GitParsePatch(ctx, root, patch)
	if err != nil {
		return nil, err
	}
	if len(parsed) != 1 || len(parsed[0].Lines) == 0 {
		return nil, errors.New("GitHub patch did not contain one text diff")
	}
	parsed[0].Path, parsed[0].Status = file.Path, file.Status
	return &parsed[0], nil
}

// openPullRequestDiff opens the remote snapshot in the same read-only editor
// used for saved diffs. Its synthetic commit identity prevents working-tree
// staging, rollback, editing or saving, even when a local file has the same path.
func (a *App) openPullRequestDiff(p *project, pr *pullRequestTab, file githubapi.PullRequestFile, parsed *core.GitDiffFile) {
	if pr.detail == nil || pr.repo == nil || parsed == nil {
		return
	}
	a.performed("github.pullRequest.diff", surfaceButton)
	key := "github:" + pr.repo.Owner + "/" + pr.repo.Name + "#" + strconv.FormatUint(pr.selected, 10)
	if pr.detail.HeadSHA != nil {
		key += ":" + *pr.detail.HeadSHA
	}
	if existing := p.diffs.showing(pr.root, key, file.Path); existing != nil {
		a.selectDiff(p, existing.id)
		return
	}
	title := i18n.SharedFormat(a.language(), "desktop.github.diff.title", map[string]string{"number": strconv.FormatUint(pr.selected, 10), "path": file.Path})
	source := &savedSource{title: title, before: pr.detail.BaseRef, after: pr.detail.HeadRef, files: []core.GitDiffFile{*parsed}}
	tab := a.showDiff(p, pr.root, key, core.GitChange{Path: file.Path, Status: file.Status}, nil, diffOrigin{saved: source})
	if tab != nil && !tab.split {
		a.layoutDiffMode(tab, true, tab.whole)
	}
}

func pullRequestHasPatch(file githubapi.PullRequestFile) bool {
	return file.Patch != nil && *file.Patch != ""
}
