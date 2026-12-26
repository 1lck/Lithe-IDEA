package workbench

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

const (
	// logLocateMaxPages bounds one git.historyLocate call (matches Core default 20).
	logLocateMaxPages = 20
	// logLocateMaxReloads bounds automatic log reloads (historyChanged or reference fallback)
	// triggered by one jump so a moving repository cannot loop.
	logLocateMaxReloads = 1
)

type historyLocator interface {
	GitHistoryLocate(ctx context.Context, request core.GitHistoryLocateRequest) (core.GitHistoryLocateResponse, error)
}

func isFullCommitHash(hash string) bool {
	if len(hash) != 40 {
		return false
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func normalizeCommitHash(hash string) string {
	return strings.ToLower(strings.TrimSpace(hash))
}

func ownWalkIndex(walks []logWalk) int {
	for i := range walks {
		if walks[i].own {
			return i
		}
	}
	return -1
}

// findCommitKeyInOrigins resolves hash within a merged commit slice, restricting matches to
// the project's own walk when present so a nested repository sharing the same hash never
// hijacks a jump originating from the project's own repository.
func findCommitKeyInOrigins(walks []logWalk, commits []core.GitCommit, origins []logOrigin, hash string) (string, bool) {
	targetWalk := ownWalkIndex(walks)
	for i, commit := range commits {
		if i >= len(origins) {
			break
		}
		if !strings.EqualFold(commit.Hash, hash) {
			continue
		}
		if targetWalk >= 0 && origins[i].walk != targetWalk {
			continue
		}
		return origins[i].key, true
	}
	return "", false
}

func (l *gitLogState) loadedCommitKey(hash string) (string, bool) {
	if l.origins != nil {
		return findCommitKeyInOrigins(l.walks, l.commits, l.origins, hash)
	}
	if _, ok := l.byHash[hash]; ok {
		return hash, true
	}
	return "", false
}

func (l *gitLogState) clearPendingLocate() {
	l.pendingSelectHash = ""
	l.pendingLocateHash = ""
	l.pendingSelectAfterReproject = ""
	l.pendingRevealHash = ""
	l.locateReloads = 0
}

// appendUniqueSlice copies existing before appending commits whose hash is not already known,
// keeping concurrent readers of the previous snapshot on its immutable prefix.
func appendUniqueSlice(existing, incoming []core.GitCommit, known func(string) bool, record func(string, int)) ([]core.GitCommit, int) {
	added := 0
	var out []core.GitCommit
	for _, commit := range incoming {
		if known(commit.Hash) {
			continue
		}
		if out == nil {
			out = make([]core.GitCommit, len(existing), len(existing)+len(incoming))
			copy(out, existing)
		}
		record(commit.Hash, len(out))
		out = append(out, commit)
		added++
	}
	if out == nil {
		return existing, 0
	}
	return out, added
}

func appendUniqueCommits(existing []core.GitCommit, byHash map[string]int, incoming []core.GitCommit) ([]core.GitCommit, map[string]int, int) {
	if byHash == nil {
		byHash = indexCommits(existing)
	}
	out, added := appendUniqueSlice(
		existing,
		incoming,
		func(hash string) bool { _, ok := byHash[hash]; return ok },
		func(hash string, idx int) { byHash[hash] = idx },
	)
	return out, byHash, added
}

func appendUniqueWalkCommits(existing, incoming []core.GitCommit) ([]core.GitCommit, int) {
	seen := make(map[string]struct{}, len(existing)+len(incoming))
	for _, commit := range existing {
		seen[commit.Hash] = struct{}{}
	}
	return appendUniqueSlice(
		existing,
		incoming,
		func(hash string) bool { _, ok := seen[hash]; return ok },
		func(hash string, _ int) { seen[hash] = struct{}{} },
	)
}

func (a *App) logLocatePagesLimit() int {
	if a.locateMaxPages > 0 {
		return min(a.locateMaxPages, 100)
	}
	return logLocateMaxPages
}

// showCommitInGitLog opens the Git Log tab, locates hash across pages when needed, selects it,
// and scrolls it into view once projected.
func (a *App) showCommitInGitLog(p *project, hash string) {
	hash = normalizeCommitHash(hash)
	if p == nil || hash == "" || p.logReads.retired {
		return
	}
	a.layout.gitTab = gitTabLog
	if !a.chrome.isOpen(catalogIndex[itemGit]) {
		a.reduceChrome(core.SetChromeOpen(itemGit, true))
	}
	l := &p.log
	l.locateReloads = 0
	l.pendingLocateHash = ""
	l.pendingSelectAfterReproject = ""
	l.pendingRevealHash = ""
	if p.git.safeMode {
		return
	}
	if !l.started {
		a.loadLog(p)
		if l.loading {
			l.pendingSelectHash = hash
		}
		return
	}
	if l.loading {
		l.pendingSelectHash = hash
		return
	}
	a.finishShowCommitInGitLog(p, hash)
	a.invalidator.Invalidate()
}

func (a *App) finishShowCommitInGitLog(p *project, target string) {
	if p == nil || target == "" || p.logReads.retired || p.git.safeMode {
		return
	}
	l := &p.log
	if key, ok := l.loadedCommitKey(target); ok {
		l.clearPendingLocate()
		if l.visibleRow(key) < 0 && l.filtered() {
			a.clearLogFilters(p)
			a.selectCommit(p, key)
			l.pendingRevealHash = key
			a.reproject(p, 0)
			return
		}
		a.selectCommit(p, key)
		if l.projStop == nil && l.visibleRow(key) >= 0 {
			l.reveal = logRevealWithFocus
		} else {
			l.pendingRevealHash = key
		}
		return
	}
	if l.stagedMerge != nil {
		if key, ok := findCommitKeyInOrigins(l.walks, l.stagedMerge.commits, l.stagedMerge.origins, target); ok {
			l.clearPendingLocate()
			if l.filtered() {
				a.clearLogFilters(p)
			}
			l.pendingSelectAfterReproject = key
			l.pendingRevealHash = key
			a.reproject(p, 0)
			return
		}
	}
	if l.loadingMore {
		l.pendingLocateHash = target
		return
	}
	if !isFullCommitHash(target) {
		return
	}
	if l.walks != nil {
		a.locateCommitInMultiRepoLog(p, target)
		return
	}
	if !l.hasMore || l.cursor == "" {
		if a.reloadLogWithoutReference(p, target) {
			return
		}
		a.reportLocateNotFound(target)
		return
	}
	locator, ok := a.kernel.(historyLocator)
	if !ok {
		a.reportLocateNotFound(target)
		return
	}
	a.locateCommitInSingleRepoLog(p, locator, target)
}

func (a *App) reloadLogWithoutReference(p *project, target string) bool {
	l := &p.log
	if l.reference == "" || l.locateReloads >= logLocateMaxReloads {
		return false
	}
	reloads := l.locateReloads + 1
	l.reference, l.referenceLabel, l.refSelected = "", "", ""
	a.loadLogFresh(p)
	if l.loading {
		l.pendingSelectHash = target
		l.locateReloads = reloads
	}
	return true
}

func (a *App) handleLocateFailure(p *project, err error) bool {
	l := &p.log
	next := l.pendingLocateHash
	l.pendingLocateHash = ""
	// log-exempt: 用户取消：取消或替换 Git 历史定位请求后不记录失败。
	if errors.Is(err, context.Canceled) {
		if next != "" {
			a.finishShowCommitInGitLog(p, next)
		}
		return false
	}
	l.moreFailed = true
	if next != "" {
		a.backgroundFailed("git_history_locate", err)
		a.finishShowCommitInGitLog(p, next)
		return false
	}
	a.operationFailed("git_history_locate", err)
	a.notifyError(a.text.Git.Failed(err.Error()))
	return false
}

func (a *App) handleLocateHistoryChanged(p *project, target string) bool {
	l := &p.log
	next := l.pendingLocateHash
	l.pendingLocateHash = ""
	if next == "" {
		next = target
	}
	if l.locateReloads < logLocateMaxReloads {
		reloads := l.locateReloads + 1
		a.loadLog(p)
		if l.loading {
			l.pendingSelectHash = next
			l.locateReloads = reloads
		}
		return false
	}
	a.reportLocateNotFound(next)
	return false
}

func (a *App) locateCommitInSingleRepoLog(p *project, locator historyLocator, target string) {
	l := &p.log
	l.loadingMore = true
	l.moreFailed = false
	gen := l.gen
	root := p.logRoot()
	reference := l.reference
	cursor := l.cursor
	resumeToken := l.resumeToken
	owner := p.ctx
	limit := min(logPageSize, max(a.gitLogLimit(), 1))
	maxPages := a.logLocatePagesLimit()

	l.readCancel = a.backgroundLogRead(p, func(ctx context.Context) logReadResult {
		resp, err := locator.GitHistoryLocate(ctx, core.GitHistoryLocateRequest{
			Root:        root,
			Reference:   reference,
			Order:       "date",
			Target:      target,
			Cursor:      cursor,
			ResumeToken: resumeToken,
			Limit:       limit,
			MaxPages:    maxPages,
		})
		return logReadResult{logPageCursor(root, resp.NextCursor), func(a *App) bool {
			if a.project != p || l.gen != gen || owner.Err() != nil {
				return false
			}
			l.stopGitLogRead()
			l.loadingMore = false
			if err != nil {
				return a.handleLocateFailure(p, err)
			}
			if resp.HistoryChanged {
				return a.handleLocateHistoryChanged(p, target)
			}
			l.commits, l.byHash, _ = appendUniqueCommits(l.commits, l.byHash, resp.Commits)
			if len(l.window) < len(l.commits) {
				l.window = nil
			}
			l.cursor = resp.NextCursor
			l.resumeToken = resp.ResumeToken
			l.hasMore = resp.HasMore
			l.moreFailed = false

			if next := l.pendingLocateHash; next != "" {
				l.pendingLocateHash = ""
				a.reproject(p, 0)
				a.finishShowCommitInGitLog(p, next)
				return true
			}
			if key, loaded := l.loadedCommitKey(target); loaded {
				l.locateReloads = 0
				if l.filtered() {
					a.clearLogFilters(p)
				}
				a.selectCommit(p, key)
				l.pendingRevealHash = key
				a.reproject(p, 0)
				return true
			}
			if !resp.HasMore && a.reloadLogWithoutReference(p, target) {
				return false
			}
			a.reproject(p, 0)
			if resp.HasMore {
				a.reportLocateBudgetExhausted(target)
			} else {
				a.reportLocateNotFound(target)
			}
			return true
		}}
	})
}

func (a *App) locateCommitInMultiRepoLog(p *project, target string) {
	l := &p.log
	walkIdx := ownWalkIndex(l.walks)
	if walkIdx < 0 {
		if p.git.isRepository() && l.locateReloads < logLocateMaxReloads {
			reloads := l.locateReloads + 1
			a.setLogRepo(p, "", "", "")
			if l.loading {
				l.pendingSelectHash = target
				l.locateReloads = reloads
			}
			return
		}
		a.reportLocateNotFound(target)
		return
	}
	w := l.walks[walkIdx]
	if w.complete || w.cursor == "" {
		if w.capped {
			a.reportLocateLimitReached(walkCommits(l.walks))
			return
		}
		a.reportLocateNotFound(target)
		return
	}
	mergedLimit := a.gitLogMergedLimit()
	room := mergedLimit - walkCommits(l.walks)
	if room <= 0 {
		a.reportLocateLimitReached(walkCommits(l.walks))
		return
	}
	limit := logPageSize
	maxPages := a.logLocatePagesLimit()
	if room < logPageSize {
		limit = room
		maxPages = 1
	} else {
		maxPages = min(maxPages, room/logPageSize)
	}
	locator, ok := a.kernel.(historyLocator)
	merger, okM := a.kernel.(historyMerger)
	if !ok || !okM {
		a.reportLocateNotFound(target)
		return
	}
	l.loadingMore = true
	l.moreFailed = false
	gen := l.gen
	owner := p.ctx
	kernel := a.kernel
	walks := slices.Clone(l.walks)

	l.readCancel = a.backgroundLogRead(p, func(ctx context.Context) logReadResult {
		closeCursor := a.logCursorCloser(ctx, kernel)
		resp, err := locator.GitHistoryLocate(ctx, core.GitHistoryLocateRequest{
			Root:        w.root,
			Order:       "date",
			Target:      target,
			Cursor:      w.cursor,
			ResumeToken: w.resumeToken,
			Limit:       limit,
			MaxPages:    maxPages,
		})
		var merged *logMergedPage
		var nextPending []int
		var mergeErr error
		if err == nil && !resp.HistoryChanged {
			updated := &walks[walkIdx]
			updated.commits, _ = appendUniqueWalkCommits(updated.commits, resp.Commits)
			if resp.HasMore && mergedLimit-walkCommits(walks) <= 0 {
				if resp.NextCursor != "" {
					closeCursor(w.root, resp.NextCursor)
				}
				resp.NextCursor = ""
				resp.ResumeToken = ""
				resp.HasMore = false
				updated.capped = true
			}
			updated.cursor = resp.NextCursor
			updated.resumeToken = resp.ResumeToken
			updated.complete = !resp.HasMore
			commits, origins, pending, mErr := mergeLogWalks(ctx, merger, walks)
			if mErr != nil {
				mergeErr = mErr
			} else {
				nextPending = pending
				merged = newLogMergedPage(commits, origins)
			}
		}
		return logReadResult{logPageCursor(w.root, resp.NextCursor), func(a *App) bool {
			if a.project != p || l.gen != gen || owner.Err() != nil {
				return false
			}
			l.stopGitLogRead()
			l.loadingMore = false
			if err != nil {
				return a.handleLocateFailure(p, err)
			}
			if resp.HistoryChanged {
				return a.handleLocateHistoryChanged(p, target)
			}
			l.walks = walks
			if mergeErr != nil {
				next := l.pendingLocateHash
				l.pendingLocateHash = ""
				// log-exempt: 用户取消：取消或替换 Git 历史归并定位请求后不记录失败。
				if errors.Is(mergeErr, context.Canceled) {
					if next != "" {
						a.finishShowCommitInGitLog(p, next)
					}
					return true
				}
				l.moreFailed = true
				if next != "" {
					a.backgroundFailed("git_history_locate", mergeErr)
					a.finishShowCommitInGitLog(p, next)
					return true
				}
				a.operationFailed("git_history_locate", mergeErr)
				a.notifyError(a.text.Git.Failed(mergeErr.Error()))
				return true
			}
			l.moreFailed = false
			l.setMergedPaging(nextPending)
			l.stagedMerge = merged

			if next := l.pendingLocateHash; next != "" {
				l.pendingLocateHash = ""
				a.finishShowCommitInGitLog(p, next)
				if !l.loading && l.stagedMerge != nil && l.projStop == nil {
					a.reproject(p, 0)
				}
				return true
			}
			if foundKey, ok := findCommitKeyInOrigins(l.walks, merged.commits, merged.origins, target); ok {
				l.locateReloads = 0
				if l.filtered() {
					a.clearLogFilters(p)
				}
				l.pendingSelectAfterReproject = foundKey
				l.pendingRevealHash = foundKey
				a.reproject(p, 0)
				return true
			}
			a.reproject(p, 0)
			if resp.HasMore {
				a.reportLocateBudgetExhausted(target)
			} else if l.walks[walkIdx].capped {
				a.reportLocateLimitReached(walkCommits(l.walks))
			} else {
				a.reportLocateNotFound(target)
			}
			return true
		}}
	})
}

func (a *App) reportLocateNotFound(target string) {
	a.operationRejected("git_history_locate", "commit_not_found")
	a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.git.log.commitNotFound", map[string]string{"hash": shortHash(target)}))
}

func (a *App) reportLocateBudgetExhausted(target string) {
	a.operationRejected("git_history_locate", "budget_exhausted")
	a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.git.log.commitNotLoadedWithinBudget", map[string]string{"hash": shortHash(target)}))
}

func (a *App) reportLocateLimitReached(count int) {
	a.operationRejected("git_history_locate", "limit_reached")
	a.notifyInfo(i18n.SharedFormat(a.language(), "desktop.git.log.limitReached", map[string]string{"count": strconv.Itoa(count)}))
}
