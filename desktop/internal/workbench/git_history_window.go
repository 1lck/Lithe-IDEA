package workbench

import (
	"context"
	"errors"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// historyWindowPlanner is the optional kernel surface for Core's pure
// git.historyWindow command so narrow fake kernels in unrelated tests continue
// to compile without implementing it.
type historyWindowPlanner interface {
	GitHistoryWindowRefreshPlan(ctx context.Context, loadedCount, pageSize int, preserveLoaded bool) (int, error)
	GitHistoryWindowExtendPlan(ctx context.Context, previous, page []string, canContinue bool) (int, error)
	GitHistoryWindowMergePage(ctx context.Context, window, page []string, pageHasMore bool) (core.GitHistoryWindowMergeResult, error)
	GitHistoryWindowReconcileSelection(ctx context.Context, window, selected []string, focused, anchor string) (core.GitHistoryWindowSelection, error)
}

type windowPlanFailure struct {
	op  string
	err error
}

func commitHashesBounded(commits []core.GitCommit, bound int) []string {
	n := len(commits)
	if bound > 0 && n > bound {
		n = bound
	}
	out := make([]string, n)
	for i := range n {
		out[i] = commits[i].Hash
	}
	return out
}

func originKeysBounded(origins []logOrigin, bound int) []string {
	n := len(origins)
	if bound > 0 && n > bound {
		n = bound
	}
	out := make([]string, n)
	for i := range n {
		out[i] = origins[i].key
	}
	return out
}

func planHistoryRefreshLimit(ctx context.Context, planner historyWindowPlanner, loadedCount, pageSize, maxLimit int, preserveLoaded bool) (int, error) {
	if maxLimit <= 0 {
		maxLimit = 1
	}
	clampedPage := min(max(pageSize, 1), min(maxLimit, core.GitHistoryWindowMaxCommits))
	if planner == nil {
		if preserveLoaded {
			return min(max(clampedPage, loadedCount), maxLimit), nil
		}
		return clampedPage, nil
	}
	planned, err := planner.GitHistoryWindowRefreshPlan(ctx, max(loadedCount, 0), clampedPage, preserveLoaded)
	if err != nil {
		return clampedPage, err
	}
	return min(max(planned, 1), maxLimit), nil
}

func extendHistoryRefreshPage(
	ctx context.Context,
	kernel Kernel,
	planner historyWindowPlanner,
	root, reference string,
	prevHashes []string,
	page core.GitHistoryPage,
	maxLimit int,
	closeCursor func(string, string),
) (core.GitHistoryPage, []windowPlanFailure, error) {
	if planner == nil || len(prevHashes) == 0 || !page.HasMore || page.NextCursor == "" {
		return page, nil, nil
	}
	var failures []windowPlanFailure
	boundedPrev := prevHashes
	if len(boundedPrev) > core.GitHistoryWindowMaxCommits {
		boundedPrev = boundedPrev[:core.GitHistoryWindowMaxCommits]
	}
	pageHashes := commitHashesBounded(page.Commits, core.GitHistoryWindowMaxCommits)
	extLimit, err := planner.GitHistoryWindowExtendPlan(ctx, boundedPrev, pageHashes, page.HasMore)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			closeCursor(root, page.NextCursor)
			page.NextCursor, page.HasMore = "", false
			return page, nil, err
		}
		failures = append(failures, windowPlanFailure{op: "git_history_window_extend", err: err})
		return page, failures, nil
	}
	if extLimit <= 0 {
		return page, nil, nil
	}
	remaining := maxLimit - len(page.Commits)
	if remaining <= 0 {
		return page, nil, nil
	}
	readCount := min(extLimit, remaining)
	extPage, extErr := kernel.GitHistoryPage(ctx, root, reference, page.NextCursor, readCount, 0, page.ResumeToken)
	if extErr != nil {
		if extPage.NextCursor != "" && extPage.NextCursor != page.NextCursor {
			closeCursor(root, extPage.NextCursor)
		}
		closeCursor(root, page.NextCursor)
		page.NextCursor, page.HasMore = "", false
		if errors.Is(extErr, context.Canceled) {
			return page, failures, extErr
		}
		failures = append(failures, windowPlanFailure{op: "git_history_window_extend", err: extErr})
		return page, failures, nil
	}
	if extPage.HistoryChanged {
		if extPage.NextCursor != "" && extPage.NextCursor != page.NextCursor {
			closeCursor(root, extPage.NextCursor)
		}
		closeCursor(root, page.NextCursor)
		page.NextCursor, page.HasMore = "", false
		// Keep page 1 visible without looping, while surfacing the truncated continuation.
		failures = append(failures, windowPlanFailure{op: "git_history_window_extend", err: errLogHistoryChanged})
		return page, failures, nil
	}
	merged, hasMore, mergeErr := mergeHistoryPage(ctx, planner, page.Commits, extPage.Commits, extPage.HasMore, maxLimit)
	if mergeErr != nil {
		if extPage.NextCursor != "" && extPage.NextCursor != page.NextCursor {
			closeCursor(root, extPage.NextCursor)
		}
		closeCursor(root, page.NextCursor)
		page.NextCursor, page.HasMore = "", false
		if errors.Is(mergeErr, context.Canceled) {
			return page, failures, mergeErr
		}
		failures = append(failures, windowPlanFailure{op: "git_history_window_merge", err: mergeErr})
		return page, failures, nil
	}
	page.Commits = merged
	page.ResumeToken = extPage.ResumeToken
	page.LimitReached = page.LimitReached || extPage.LimitReached
	if hasMore && extPage.NextCursor != "" {
		page.NextCursor = extPage.NextCursor
		page.HasMore = true
		return page, failures, nil
	}
	if extPage.NextCursor != "" {
		closeCursor(root, extPage.NextCursor)
	}
	page.NextCursor = ""
	page.HasMore = false
	return page, failures, nil
}

// mergeHistoryPage appends unique incoming commits onto a fresh backing slice so
// concurrent readers holding the previous snapshot never race with the append.
func mergeHistoryPage(
	ctx context.Context,
	planner historyWindowPlanner,
	loaded, incoming []core.GitCommit,
	pageHasMore bool,
	maxLimit int,
) ([]core.GitCommit, bool, error) {
	if planner == nil {
		out := append(slices.Clip(loaded), incoming...)
		return out, pageHasMore, nil
	}
	if len(loaded) < core.GitHistoryWindowMaxCommits && len(loaded)+len(incoming) <= core.GitHistoryWindowMaxCommits {
		windowHashes := commitHashesBounded(loaded, 0)
		pageHashes := commitHashesBounded(incoming, 0)
		merged, err := planner.GitHistoryWindowMergePage(ctx, windowHashes, pageHashes, pageHasMore)
		if err != nil {
			return loaded, false, err
		}
		if len(merged.Append) == 0 {
			return loaded, false, nil
		}
		out := make([]core.GitCommit, len(loaded), len(loaded)+len(merged.Append))
		copy(out, loaded)
		for _, idx := range merged.Append {
			out = append(out, incoming[idx])
			if maxLimit > 0 && len(out) >= maxLimit {
				break
			}
		}
		hasMore := merged.HasMore
		if maxLimit > 0 && len(out) >= maxLimit {
			hasMore = false
		} else if maxLimit > core.GitHistoryWindowMaxCommits && len(out) == core.GitHistoryWindowMaxCommits && pageHasMore {
			// When the user configured GitLogLimit > 5000, don't let Core's 5000-entry
			// window cap stop continuation paging if more history exists beyond 5000.
			hasMore = true
		}
		return out, hasMore, nil
	}
	// Beyond Core's 5000-identity mergePage bound, deduplicate locally while
	// respecting maxLimit and ending empty continuations so paging stops cleanly.
	if maxLimit > 0 && len(loaded) >= maxLimit {
		return loaded, false, nil
	}
	seen := make(map[string]struct{}, len(loaded)+len(incoming))
	for i := range loaded {
		seen[loaded[i].Hash] = struct{}{}
	}
	capHint := len(loaded) + len(incoming)
	if maxLimit > 0 && capHint > maxLimit {
		capHint = maxLimit
	}
	var out []core.GitCommit
	for i := range incoming {
		if _, dup := seen[incoming[i].Hash]; dup {
			continue
		}
		seen[incoming[i].Hash] = struct{}{}
		if out == nil {
			out = make([]core.GitCommit, len(loaded), capHint)
			copy(out, loaded)
		}
		out = append(out, incoming[i])
		if maxLimit > 0 && len(out) >= maxLimit {
			break
		}
	}
	if out == nil {
		return loaded, false, nil
	}
	hasMore := pageHasMore && (maxLimit <= 0 || len(out) < maxLimit)
	return out, hasMore, nil
}

func reconcileHistorySelection(ctx context.Context, planner historyWindowPlanner, window []string, prevSelected string) (string, error) {
	if prevSelected == "" || planner == nil {
		return "", nil
	}
	sel, err := planner.GitHistoryWindowReconcileSelection(ctx, window, []string{prevSelected}, prevSelected, prevSelected)
	if err != nil {
		return "", err
	}
	if sel.Focused != "" {
		return sel.Focused, nil
	}
	if len(sel.Selected) > 0 {
		return sel.Selected[0], nil
	}
	return "", nil
}

func (a *App) logWindowFailures(failures []windowPlanFailure) {
	for _, f := range failures {
		if f.err != nil && !errors.Is(f.err, context.Canceled) {
			a.backgroundFailed(f.op, f.err)
		}
	}
}
