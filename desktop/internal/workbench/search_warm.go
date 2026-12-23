package workbench

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// searchWarmKey identifies the Core trigram content index variant that
// workspace.searchIndex.warm builds (default !includeGenerated && !followSymlinks).
type searchWarmKey struct {
	maxFileBytes     uint64
	includeIgnored   bool
	indexingRevision uint64
}

// warmInvalidation lets an interactive search wait for an in-flight warm's
// leading InvalidateWorkspaceSearch to finish instead of issuing a second one
// or reading stale postings before invalidation completes.
type warmInvalidation struct {
	done               chan struct{}
	err                error
	findFallback       atomic.Bool
	everywhereFallback atomic.Bool
}

// prepareProjectSearchWarm attaches Find in Files' shared watch when eligible
// and starts background warming once the watch is ready.
func (a *App) prepareProjectSearchWarm(p *project) {
	if p == nil || p.standalone || p.root == "" || a.searchView.scopeMode == "openFiles" {
		return
	}
	if a.searchView.includeGenerated || a.searchView.followSymlinks {
		a.maybeWarmSearchIndex(p)
		return
	}
	s := &p.search
	wasAttached := s.watchAttached
	s.watchAttached = true
	if !wasAttached && s.watchReady && !s.watchAvailable && s.watch != nil && p.remote == nil {
		_, _, err := s.watch.state()
		if err != nil {
			a.operationFailed("workspace_search_watch", err)
		}
		a.notifyError(i18n.Shared(a.language(), "desktop.search.watchUnavailable"))
	}
	if s.watch == nil {
		a.startProjectSearchWatch(p)
		return
	}
	if s.watchReady {
		a.maybeWarmSearchIndex(p)
	}
}

// prepareEverywhereSearchWarm attaches Search Everywhere's shared watch when
// eligible and starts background warming once the watch is ready.
func (a *App) prepareEverywhereSearchWarm(p *project) {
	if p == nil || p.everywhereActionsOnly() || p.root == "" {
		return
	}
	a.startEverywhereWatch(p)
	if p.everywhere.watchReady {
		a.maybeWarmSearchIndex(p)
	}
}

// cancelWarmSearchIndex cancels any in-flight warm and synchronously restores
// any fullResync flag it consumed if its leading invalidation may not finish.
func (a *App) cancelWarmSearchIndex(p *project) {
	if p == nil {
		return
	}
	s := &p.search
	s.warmGen++
	if s.warmInvalidated != nil {
		if s.warmConsumedFindFull {
			s.fullResync = true
		}
		if s.warmConsumedEverywhereFull {
			p.everywhere.fullResync = true
		}
	}
	s.warmRunning = false
	s.warmConsumedFindFull = false
	s.warmConsumedEverywhereFull = false
	s.warmInvalidated = nil
	if s.warmCancel != nil {
		s.warmCancel()
		s.warmCancel = nil
	}
}

// invalidateSearchWarm drops warm readiness and cancels any in-flight warm.
func (a *App) invalidateSearchWarm(p *project) {
	if p == nil {
		return
	}
	a.cancelWarmSearchIndex(p)
	p.search.warmReady = false
	p.search.warmFailedInv = nil
	p.search.warmFailedEverywhereInv = nil
}

// cancelSearchWarmIfUnused stops background warming once neither search surface
// remains open.
func (a *App) cancelSearchWarmIfUnused(p *project) {
	if p == nil {
		return
	}
	if !a.chrome.isOpen(catalogIndex[itemFind]) && !a.everywhereView.open {
		a.cancelWarmSearchIndex(p)
	}
}

// maybeWarmSearchIndex warms Core's trigram search index on demand for an open,
// watched Find in Files or Search Everywhere panel whose options match Core's
// default (!includeGenerated && !followSymlinks) index variant.
func (a *App) maybeWarmSearchIndex(p *project) {
	if p == nil || p.standalone || p.root == "" {
		return
	}
	if a.searchView.scopeMode == "openFiles" && !a.everywhereView.open {
		return
	}
	findEligible := a.chrome.isOpen(catalogIndex[itemFind]) &&
		p.search.watchAttached &&
		p.search.watchReady &&
		p.search.watchAvailable &&
		!a.searchView.includeGenerated &&
		!a.searchView.followSymlinks &&
		!p.remoteWatchMisses(false)
	everywhereEligible := a.everywhereView.open &&
		!p.everywhereActionsOnly() &&
		p.everywhere.watchAttached &&
		p.everywhere.watchReady &&
		p.everywhere.watchAvailable &&
		!a.everywhereView.includeGenerated &&
		!a.everywhereView.followSymlinks &&
		!p.remoteWatchMisses(false)
	if !findEligible && !everywhereEligible {
		a.cancelWarmSearchIndex(p)
		return
	}
	if p.search.running || p.everywhere.running {
		return
	}
	includeIgnored := a.searchView.includeIgnored
	if everywhereEligible {
		includeIgnored = a.everywhereView.includeIgnored
	}
	warmKey := searchWarmKey{
		maxFileBytes:     a.searchPreferences.MaxFileBytes,
		includeIgnored:   includeIgnored,
		indexingRevision: p.indexing.status.Revision,
	}
	findMatch := findEligible && a.searchView.includeIgnored == includeIgnored
	everywhereMatch := everywhereEligible && a.everywhereView.includeIgnored == includeIgnored
	newInvalidate := (findMatch && p.search.fullResync) || (everywhereMatch && p.everywhere.fullResync)
	if !newInvalidate {
		if p.search.warmRunning && p.search.warmKey == warmKey {
			return
		}
		if p.search.warmReady && p.search.warmKey == warmKey {
			return
		}
	}
	findConsumedFull := findMatch && (p.search.fullResync || (p.search.warmInvalidated != nil && p.search.warmConsumedFindFull))
	everywhereConsumedFull := everywhereMatch && (p.everywhere.fullResync || (p.search.warmInvalidated != nil && p.search.warmConsumedEverywhereFull))
	needsInvalidate := findConsumedFull || everywhereConsumedFull

	a.cancelWarmSearchIndex(p)
	s := &p.search
	s.warmGen++
	gen := s.warmGen
	s.warmKey = warmKey
	s.warmRunning = true
	s.warmReady = false
	s.warmConsumedFindFull = findConsumedFull
	s.warmConsumedEverywhereFull = everywhereConsumedFull
	s.indexUsed = true
	if findConsumedFull {
		s.fullResync = false
		s.warmFailedInv = nil
	}
	if everywhereConsumedFull {
		p.everywhere.fullResync = false
		s.warmFailedEverywhereInv = nil
	}

	var inv *warmInvalidation
	if needsInvalidate {
		inv = &warmInvalidation{done: make(chan struct{})}
		s.warmInvalidated = inv
	}
	finished := make(chan struct{})
	s.warmDone = finished
	kernel, root := a.kernel, p.root
	request := core.WorkspaceSearchIndexWarmRequest{
		Root:           root,
		MaxFileBytes:   warmKey.maxFileBytes,
		IncludeIgnored: warmKey.includeIgnored,
	}
	cancel := a.background(p, searchTimeout, func(ctx context.Context) func(*App) {
		defer close(finished)
		var err error
		closedInv := false
		if inv != nil {
			defer func() {
				if !closedInv {
					inv.err = errors.New("search index invalidation aborted")
					close(inv.done)
				}
			}()
			invErr := kernel.InvalidateWorkspaceSearch(ctx, root)
			inv.err = invErr
			closedInv = true
			close(inv.done)
			err = invErr
		}
		if err == nil {
			_, err = kernel.WarmWorkspaceSearch(ctx, request)
		}
		return func(a *App) {
			sameGen := p.search.warmGen == gen
			if sameGen {
				p.search.warmRunning = false
				p.search.warmCancel = nil
				p.search.warmConsumedFindFull = false
				p.search.warmConsumedEverywhereFull = false
				if p.search.warmInvalidated == inv {
					p.search.warmInvalidated = nil
				}
			}
			if err != nil {
				if sameGen {
					if findConsumedFull && (inv == nil || !inv.findFallback.Load()) {
						p.search.fullResync = true
						p.search.warmFailedInv = inv
					}
					if everywhereConsumedFull && (inv == nil || !inv.everywhereFallback.Load()) {
						p.everywhere.fullResync = true
						p.search.warmFailedEverywhereInv = inv
					}
				}
				if errors.Is(err, context.Canceled) {
					// log-exempt: 用户取消：关闭搜索、切换选项或项目关闭已取消后台索引预热。
					return
				}
				a.backgroundFailed("workspace_search_index_warm", p.logError(err))
				return
			}
			if sameGen {
				p.search.warmReady = true
			}
		}
	})
	s.warmCancel = cancel
}

func waitWarmInvalidation(ctx context.Context, inv *warmInvalidation, everywhere bool) (needFull bool, err error) {
	if inv == nil {
		return false, nil
	}
	select {
	case <-inv.done:
		if inv.err != nil {
			if everywhere {
				inv.everywhereFallback.Store(true)
			} else {
				inv.findFallback.Store(true)
			}
			return true, nil
		}
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}
