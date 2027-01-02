package workbench

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// The query and mask fields are named by the application so the window can
// move the keyboard to the query (Find in Files) and tests can address them.
var (
	searchQueryID = tree.ID(shellPage, "project-search-query")
	searchMaskID  = tree.ID(shellPage, "project-search-mask")
)

const (
	searchResultHeight = 24
	searchMaxResults   = 200
	// searchDebounce is the longest wait for another key before a search.
	searchDebounce          = 250 * time.Millisecond
	searchTimeout           = 30 * time.Second
	searchEventLimit        = 4096
	searchUpdateLimit       = 512
	searchSelectionMaxBytes = 4096
)

// The two ways a directory watch stops keeping the project tree or a search index up to date
// change by change: the watcher fell behind and dropped events, or more changes arrived than
// searchEventLimit lets the window apply one by one. Either way the window rebuilds from a
// fresh listing without telling the user, so the log records it as background work it fell
// back from (backgroundFailed).
var (
	errWatchEventsLost = errors.New("directory watch lost events")
	errWatchEventLimit = errors.New("directory watch changes exceeded the incremental update limit")
)

type searchQuery struct {
	text, mask, scope, scopePathsKey string
	openFiles                        bool
	matchCase, wholeWords, regex     bool
	includeIgnored                   bool
	includeGenerated, followSymlinks bool
}

// scopePaths returns the exact project-relative scope paths carried from a multi-selection,
// or nil when scope filtering comes from scope expression text.
func (q searchQuery) scopePaths() []string {
	if q.scopePathsKey == "" {
		return nil
	}
	return strings.Split(q.scopePathsKey, "\x00")
}

// searchView contains only controls and options; results belong to a project.
type searchView struct {
	scopeMode                                        string
	scopeModule                                      string
	scope                                            ui.Field
	selectedScopePaths                               []string
	selectedScopeText                                string
	includeIgnored                                   bool
	includeGenerated, followSymlinks                 bool
	query, mask                                      ui.Field
	queryEditor                                      *text.Editor
	optionsOpen, matchCase, wholeWords, regex, focus bool
	// replace is the Replace in Files field, shown while replaceOpen.
	replace     ui.Field
	replaceOpen bool
	// list is the result list's selection and scroll.
	list ui.ListState
	// delay is overridden in deterministic tests; negative means the normal delay.
	delay time.Duration
}

func (v *searchView) reset() {
	v.query.SetText("")
	v.mask.SetText("")
	v.scope.SetText("")
	v.scopeMode, v.scopeModule = "project", ""
	v.selectedScopePaths, v.selectedScopeText = nil, ""
	v.includeIgnored = false
	v.includeGenerated, v.followSymlinks = false, false
	v.replace.SetText("")
	v.replaceOpen = false
	v.optionsOpen, v.matchCase, v.wholeWords, v.regex, v.focus = false, false, false, false, false
	v.list = ui.ListState{}
}

// activeScope resolves whether the custom scope comes from exact selected tree paths or a
// user-edited scope expression. While the text matches what the tree selection filled in,
// Core receives ScopePaths directly so special path characters (commas, wildcards, leading
// '!') are preserved verbatim; any edit or mode switch falls back to ScopeExpression.
func (v *searchView) activeScope() (expression, pathsKey string) {
	if v.scopeMode == "custom" && len(v.selectedScopePaths) > 0 && v.scope.Text() == v.selectedScopeText {
		return "", strings.Join(v.selectedScopePaths, "\x00")
	}
	if len(v.selectedScopePaths) > 0 || v.selectedScopeText != "" {
		v.selectedScopePaths, v.selectedScopeText = nil, ""
	}
	return v.scope.Text(), ""
}

type projectSearch struct {
	counts                     *core.WorkspaceSearchCounts
	countDone                  <-chan struct{}
	countFailed                bool
	countRevision              uint64
	countCancel                context.CancelFunc
	request                    core.WorkspaceSearchRequest
	cursor                     *string
	next                       bool
	want                       searchQuery
	generation                 uint64
	cancel                     context.CancelFunc
	running, loading           bool
	indexUsed                  bool
	matches                    []core.WorkspaceSearchMatch
	pendingMatches             []core.WorkspaceSearchMatch
	excluded                   bool
	excludedFiles              map[string]bool
	excludeGen                 uint64
	openTargets                map[string]openFileSearchTarget
	collapsed                  map[string]bool
	presentation               core.SearchPresentation
	presentationGeneration     uint64
	failed                     bool
	watch                      *documentWatch
	watchAttached              bool
	watchReady                 bool
	watchAvailable             bool
	fullResync                 bool
	pending                    []string
	done                       <-chan struct{}
	warmGen                    uint64
	warmKey                    searchWarmKey
	warmRunning                bool
	warmReady                  bool
	warmConsumedFindFull       bool
	warmConsumedEverywhereFull bool
	warmCancel                 context.CancelFunc
	warmDone                   <-chan struct{}
	warmInvalidated            *warmInvalidation
	warmFailedInv              *warmInvalidation
	warmFailedEverywhereInv    *warmInvalidation

	// pace and openPace are how long a search of the folder and of the open files takes, which
	// is how long typing waits for it.
	pace, openPace pacing.Pace
}

func (p *project) hasInteractiveWatchConsumer() bool {
	return p != nil && (p.search.watchAttached || p.everywhere.watchAttached || p.tree.recursiveWatch)
}

func (p *project) hasSharedWatchConsumer() bool {
	return p != nil && (p.hasInteractiveWatchConsumer() || p.build.watchAttached || p.lspWatch.watchAttached)
}

// backgroundWatchOwner names the single background consumer responsible for
// reporting and resetting a failed or resynced shared watch when no interactive
// consumer (Find in Files, Search Everywhere, or recursive Project tree) is attached.
func (a *App) backgroundWatchOwner(p *project) string {
	if p == nil || p.hasInteractiveWatchConsumer() {
		return ""
	}
	if p.build.watchAttached {
		return "build_marker_watch"
	}
	if p.lspWatch.watchAttached {
		return "lsp_workspace_watch"
	}
	return ""
}

func (a *App) releaseSharedWatchIfUnused(p *project) {
	if p == nil || p.hasSharedWatchConsumer() || p.search.watch == nil {
		return
	}
	p.search.watch.close()
	p.search.watch = nil
	p.search.watchReady, p.search.watchAvailable = false, false
}

func (a *App) cancelProjectSearch(p *project) {
	if p.search.countCancel != nil {
		p.search.countCancel()
		p.search.countCancel = nil
	}
	p.search.counts = nil
	p.search.generation++
	p.search.presentationGeneration++
	p.search.request = core.WorkspaceSearchRequest{}
	p.search.cursor = nil
	p.search.matches = nil
	p.search.pendingMatches = nil
	p.search.excluded = false
	p.search.excludedFiles = nil
	p.search.openTargets = nil
	p.search.presentation = core.SearchPresentation{}
	p.search.want = searchQuery{}
	p.search.loading = false
	a.searchView.optionsOpen = false
	if p.search.cancel != nil {
		p.search.cancel()
	}
	p.search.watchAttached = false
	a.cancelSearchWarmIfUnused(p)
	a.releaseSharedWatchIfUnused(p)
	p.search.pending = nil
	p.search.fullResync = true
	p.search.warmFailedInv = nil
}

// Register away from the window thread: Linux may need to walk the tree and
// create one OS registration for every directory.
func (a *App) startProjectSearchWatch(p *project) {
	s := &p.search
	if s.watch != nil {
		return
	}
	slot := &documentWatch{}
	s.watch = slot
	s.watchReady, s.watchAvailable = false, false
	if p.everywhere.watchAttached {
		p.everywhere.watchReady, p.everywhere.watchAvailable = false, false
	}
	wake := func() { a.post(func(a *App) { a.drainProjectSearchWatch(p, slot) }) }
	if p.remote != nil {
		// A remote workspace's folder is on the host, which the local watch cannot observe: the
		// host watch feeds the index instead (remoteSearchChanged), and while it does not watch
		// every query builds the index from the host again.
		slot.finish(nil, nil)
		wake()
		return
	}
	a.tasks.running.Add(1)
	go func() {
		defer a.tasks.running.Done()
		watch, err := app.WatchTree(p.root, nil, wake)
		var observed documentDirectoryWatch
		if watch != nil {
			observed = watch
		}
		slot.finish(observed, err)
		wake()
	}()
}

func (a *App) drainProjectSearchWatch(p *project, slot *documentWatch) {
	s := &p.search
	if a.project != p || s.watch != slot {
		return
	}
	watch, ready, err := slot.state()
	available := watch != nil || p.remoteWatching()
	if ready {
		s.watchReady, s.watchAvailable, s.fullResync = true, available, true
		if err != nil && s.watchAttached {
			a.operationFailed("workspace_search_watch", err)
			a.notifyError(i18n.Shared(a.language(), "desktop.search.watchUnavailable"))
		}
	}
	changed := false
	var events app.DirectoryChanges
	if watch != nil {
		events = watch.Changes(nil)
		if events.Resync {
			operation := "workspace_search_incremental_update"
			if !s.watchAttached && !p.everywhere.watchAttached && p.tree.recursiveWatch {
				operation = "project_tree_watch"
			} else if owner := a.backgroundWatchOwner(p); owner != "" {
				operation = owner
			}
			a.backgroundFailed(operation, errWatchEventsLost)
			a.invalidateSearchWarm(p)
			// The root may have been replaced, so install a fresh watch before
			// rebuilding. The new watch covers changes during the rebuild.
			slot.close()
			s.watch = nil
			s.pending = nil
			s.fullResync = true
			a.startProjectSearchWatch(p)
			// A lost change of the working tree may have changed the Git status too.
			a.observeWorktreeChange(p)
			if !a.refreshGitIndexing(p) {
				a.observeWorkspaceStructureChanges(p, nil, true)
			}
			a.observeVcsWorkspaceChanges(p, nil, true)
			changed = true
		} else if len(events.Names) > 0 {
			wasFindFull := s.fullResync
			a.queueSearchChanges(&s.pending, &s.fullResync, events.Names)
			if s.fullResync && !wasFindFull {
				a.invalidateSearchWarm(p)
			}
			a.refreshIndexingForChangedFiles(p, events.Names)
			a.observeWorkspaceStructureChanges(p, events.Names, false)
			a.observeVcsWorkspaceChanges(p, events.Names, false)
			changed = true
		}
	}
	if p.everywhere.watchAttached {
		wasEverywhereFull := p.everywhere.fullResync
		a.applyEverywhereWatch(p, ready, available, err, events)
		if p.everywhere.fullResync && !wasEverywhereFull {
			a.invalidateSearchWarm(p)
		}
	}
	if p.tree.recursiveWatch {
		a.applyTreeRecursiveWatch(p, ready, watch != nil, err, events)
	}
	if p.build.watchAttached {
		a.applyBuildMarkerWatch(p, ready, watch != nil, err, events)
	}
	if p.lspWatch.watchAttached {
		a.applyLSPWorkspaceWatch(p, ready, watch != nil, err, events)
	}
	if changed && !s.want.openFiles {
		a.projectSearchOutdated(p)
	}
	if !s.want.openFiles && s.watchReady && !s.running && strings.TrimSpace(s.want.text) != "" {
		a.runProjectSearch(p)
	}
	if ready || changed {
		a.maybeWarmSearchIndex(p)
	}
}

// queueSearchChanges adds names, changed paths relative to the folder, to a search's pending
// changes, which update the index before its next query. More than searchEventLimit of them
// build the index again instead (full), and none are kept while that is due.
func (a *App) queueSearchChanges(pending *[]string, full *bool, names []string) {
	if len(*pending)+len(names) > searchEventLimit {
		a.backgroundFailed("workspace_search_incremental_update", errWatchEventLimit)
		*pending, *full = nil, true
	} else if !*full {
		*pending = append(*pending, names...)
	}
}

// requeueSearchChanges puts the changes of a search cancelled before it touched the index back in
// front of those that arrived since; full says that the next search reads the whole folder anyway.
func requeueSearchChanges(paths, pending []string, full bool) []string {
	if full || len(paths) == 0 {
		return pending
	}
	return append(slices.Clip(paths), pending...)
}

// searchWait is how long a search waits for another key: about as long as the last one took, and
// limit for one that first has to read the whole folder again.
func searchWait(pace *pacing.Pace, limit time.Duration, full bool) time.Duration {
	if full {
		return limit
	}
	return pace.Wait(limit)
}

// projectSearchOutdated drops the Find in Files query and counts running after the folder
// changed; the caller runs the query again.
func (a *App) projectSearchOutdated(p *project) {
	s := &p.search
	if s.countCancel != nil {
		s.countCancel()
		s.countCancel = nil
	}
	s.counts = nil
	s.countFailed = false
	s.generation++
	if s.cancel != nil {
		s.cancel()
	}
	if strings.TrimSpace(s.want.text) != "" {
		s.loading = true
	}
}

// updateProjectSearch keeps at most one kernel operation running. Each newer
// request cancels the old one; a completed stale operation starts its successor.
func (a *App) updateProjectSearch(p *project, query searchQuery) {
	s := &p.search
	if s.want == query {
		return
	}
	s.want = query
	if s.countCancel != nil {
		s.countCancel()
		s.countCancel = nil
	}
	s.counts = nil
	s.countFailed = false
	s.generation++
	s.matches, s.pendingMatches, s.failed = nil, nil, false
	s.excluded, s.excludedFiles = false, nil
	s.openTargets = nil
	s.cursor, s.next = nil, false
	s.collapsed = make(map[string]bool)
	s.presentation = core.SearchPresentation{}
	s.presentationGeneration++
	a.searchView.list.ScrollTo(0, ui.ListStart)
	if s.cancel != nil {
		s.cancel()
	}
	if strings.TrimSpace(query.text) == "" {
		s.loading = false
		if !query.openFiles && a.chrome.isOpen(catalogIndex[itemFind]) {
			a.prepareProjectSearchWarm(p)
		}
		return
	}
	s.loading = true
	if query.openFiles {
		if !s.running {
			a.runProjectSearch(p)
		}
		return
	}
	wasAttached := s.watchAttached
	s.watchAttached = true
	// A remote workspace's search waits for no local watch; the host watch tells the user once
	// when it cannot watch the folder (remoteWatchUnavailable).
	if !wasAttached && s.watchReady && !s.watchAvailable && s.watch != nil && p.remote == nil {
		_, _, err := s.watch.state()
		if err != nil {
			a.operationFailed("workspace_search_watch", err)
		}
		a.notifyError(i18n.Shared(a.language(), "desktop.search.watchUnavailable"))
	}
	if s.watch == nil {
		a.startProjectSearchWatch(p)
	}
	if !s.running && s.watchReady {
		a.runProjectSearch(p)
	}
}

func (a *App) refreshProjectSearch(p *project) {
	query := p.search.want
	if !query.openFiles {
		a.invalidateSearchWarm(p)
		p.search.fullResync = true
	}
	p.search.want = searchQuery{}
	a.updateProjectSearch(p, query)
	if strings.TrimSpace(query.text) == "" {
		if !query.openFiles && a.chrome.isOpen(catalogIndex[itemFind]) {
			a.prepareProjectSearchWarm(p)
		}
		if a.everywhereView.open {
			a.prepareEverywhereSearchWarm(p)
		}
	}
}

func (a *App) runProjectSearch(p *project) {
	s := &p.search
	if s.running || (!s.want.openFiles && !s.watchReady) || strings.TrimSpace(s.want.text) == "" {
		return
	}
	if s.want.openFiles {
		a.runOpenFilesSearch(p, s.want, s.generation)
		return
	}
	query, generation := s.want, s.generation
	waitInv := s.warmInvalidated
	next := s.next
	s.next = false
	full, paths := false, []string(nil)
	if !next {
		full, paths = s.fullResync || !s.watchAvailable || p.remoteWatchMisses(query.includeGenerated), s.pending
		s.fullResync, s.pending = false, nil
	}
	s.indexUsed = true
	ctx, cancel := context.WithCancel(p.ctx)
	s.cancel, s.running = cancel, true
	finished := make(chan struct{})
	s.done = finished
	delay := a.searchView.delay
	if delay < 0 {
		delay = searchWait(&s.pace, searchDebounce, full)
	}
	kernel, root := a.kernel, p.root
	previous := slices.Clone(s.currentMatches())
	excludedFiles := maps.Clone(s.excludedFiles)
	excludeGen := s.excludeGen
	collapsed := []string{}
	for path, value := range s.collapsed {
		if value {
			collapsed = append(collapsed, path)
		}
	}
	snapshots := captureSearchText(p)
	request := s.request
	if !next {
		noFileResults := 0
		request = core.WorkspaceSearchRequest{Root: root, Query: query.text, FileMask: query.mask,
			CaseSensitive: query.matchCase, WholeWords: query.wholeWords, RegularExpression: query.regex,
			MaxResults: searchMaxResults, MaxFileResults: &noFileResults, IncludeContentRanges: true,
			PageSize: 50, MaxFileBytes: a.searchPreferences.MaxFileBytes,
			ScopeExpression: query.scope, ScopePaths: query.scopePaths(), IncludeIgnored: query.includeIgnored,
			IncludeGenerated: query.includeGenerated, FollowSymlinks: query.followSymlinks}
		s.request = request
	} else {
		request.Cursor = s.cursor
	}
	a.background(p, 0, func(context.Context) func(*App) {
		defer close(finished)
		defer cancel()
		if !next && delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return func(a *App) {
					s.pending = requeueSearchChanges(paths, s.pending, full || s.fullResync)
					a.finishProjectSearch(p, generation, nil, ctx.Err(), full)
				}
			}
		}
		began := time.Now()
		if !next {
			request.TextOverrides = materializeSearchText(snapshots)
		}
		operation, done := context.WithTimeout(ctx, searchTimeout)
		defer done()
		var err error
		if !next {
			var warmFailed bool
			warmFailed, err = waitWarmInvalidation(operation, waitInv, false)
			if warmFailed {
				full = true
			}
		}
		if err == nil && !next {
			err = synchronizeSearchIndex(operation, kernel, root, full, paths)
		}
		var matches []core.WorkspaceSearchMatch
		var cursor *string
		if err == nil {
			page, pageErr := kernel.SearchWorkspacePage(operation, request)
			matches, cursor, err = page.Matches, page.NextCursor, pageErr
		}
		took := time.Since(began)
		if next && err == nil {
			if cursor != nil && ((request.Cursor != nil && *cursor == *request.Cursor) || len(matches) == 0) {
				err = errors.New("search page did not advance")
			} else {
				if len(excludedFiles) > 0 {
					filtered := make([]core.WorkspaceSearchMatch, 0, len(matches))
					for _, m := range matches {
						if !excludedFiles[m.Path] {
							filtered = append(filtered, m)
						}
					}
					matches = filtered
				}
				matches = append(previous, matches...)
			}
		}
		var presentation core.SearchPresentation
		if err == nil {
			identities := make([]string, len(matches))
			for i := range matches {
				identities[i] = matches[i].Path
			}
			presentation, err = core.NewClient().SearchPresentation(operation, identities, collapsed)
		}
		return func(a *App) {
			if !next && !full {
				s.pace.Took(took, err == nil)
			}
			if generation == s.generation && excludeGen != s.excludeGen {
				s.running, s.cancel = false, nil
				s.loading = false
				return
			}
			if err == nil && !next && generation == s.generation && waitInv != nil && s.warmFailedInv == waitInv {
				s.warmFailedInv = nil
				s.fullResync = false
			}
			if generation == s.generation && err == nil {
				s.cursor = cursor
				s.request = request
				s.request.Cursor = nil
				s.presentation = presentation
				s.presentationGeneration++
			}
			a.finishProjectSearch(p, generation, matches, err, full || len(paths) > 0)
			if generation == s.generation && err == nil && !s.excluded {
				needsCounts := !next
				for _, match := range matches[max(0, len(matches)-50):] {
					if s.counts != nil {
						if _, exists := s.counts.FileOccurrences[match.Path]; !exists {
							needsCounts = true
						}
					}
				}
				if needsCounts {
					a.countProjectSearch(p, request, generation)
				}
			}
		}
	})
}

func (a *App) loadMoreProjectSearch(p *project) {
	s := &p.search
	if s.running || s.failed || s.cursor == nil {
		return
	}
	s.next = true
	a.runProjectSearch(p)
}

// Count after publishing the first page so a complete scan cannot delay navigation.
func (a *App) countProjectSearch(p *project, request core.WorkspaceSearchRequest, generation uint64) {
	if p.search.countCancel != nil {
		p.search.countCancel()
	}
	p.search.countRevision++
	countRevision := p.search.countRevision
	ctx, cancel := context.WithCancel(p.ctx)
	p.search.countCancel = cancel
	p.search.countFailed = false
	finished := make(chan struct{})
	p.search.countDone = finished
	// Only loaded headings cross the bridge; totals still cover the full query.
	seen := map[string]bool{}
	for _, match := range p.search.matches[max(0, len(p.search.matches)-50):] {
		if !seen[match.Path] {
			request.CountPaths = append(request.CountPaths, match.Path)
			seen[match.Path] = true
		}
	}
	kernel := a.kernel
	a.background(p, searchTimeout, func(deadline context.Context) func(*App) {
		defer close(finished)
		defer cancel()
		stop := context.AfterFunc(deadline, cancel)
		defer stop()
		counts, err := kernel.CountWorkspaceSearch(ctx, request)
		return func(a *App) {
			if generation != p.search.generation || countRevision != p.search.countRevision {
				return
			}
			p.search.countCancel = nil
			if err != nil {
				p.search.countFailed = true
				if !errors.Is(err, context.Canceled) {
					a.backgroundFailed("workspace_search_count", p.logError(err))
				}
				return
			}
			if previous := p.search.counts; previous != nil {
				for path, count := range previous.FileOccurrences {
					if _, exists := counts.FileOccurrences[path]; !exists {
						counts.FileOccurrences[path] = count
					}
				}
			}
			p.search.counts = &counts
		}
	})
}

// synchronizeSearchIndex delegates visibility and incremental updates to Core.
// A lost or excessively large event batch requires a complete rebuild instead.
func synchronizeSearchIndex(ctx context.Context, kernel Kernel, root string, full bool, paths []string) error {
	if full {
		return kernel.InvalidateWorkspaceSearch(ctx, root)
	}
	if len(paths) == 0 {
		return nil
	}
	filtered, err := kernel.FilterWorkspaceChanges(ctx, paths)
	if err != nil {
		return err
	}
	if len(filtered) > searchUpdateLimit {
		return kernel.InvalidateWorkspaceSearch(ctx, root)
	}
	if len(filtered) == 0 {
		return nil
	}
	return kernel.UpdateWorkspaceSearch(ctx, root, filtered)
}

// releaseProjectSearch drops Core's index after the project closes so switching
// among projects does not retain every workspace inventory for the whole session.
// A remote workspace's session has ended by then, so this drops only the index of
// its empty placeholder; the indexes Core keyed by the session stay until Core
// drops them when a session closes (#2277).
func (a *App) releaseProjectSearch(p *project) {
	a.cancelWarmSearchIndex(p)
	if p.search.countCancel != nil {
		p.search.countCancel()
		p.search.countCancel = nil
	}
	if p.search.watch != nil {
		p.search.watch.close()
		p.search.watch = nil
	}
	if !p.search.indexUsed {
		return
	}
	kernel, root, sink, finished, everywhereFinished := a.kernel, p.root, a.logSink, p.search.done, p.everywhere.done
	countFinished, warmFinished := p.search.countDone, p.search.warmDone
	a.background(nil, kernelCallTimeout, func(ctx context.Context) func(*App) {
		var err error
		for _, job := range []<-chan struct{}{finished, everywhereFinished, countFinished, warmFinished} {
			if job == nil || err != nil {
				continue
			}
			select {
			case <-job:
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		if err == nil {
			err = kernel.InvalidateWorkspaceSearch(ctx, root)
		}
		if err != nil && !errors.Is(err, context.Canceled) && sink != nil {
			sink.Emit(backgroundFailedLevel, backgroundFailedEvent, "", operationFailedFields("workspace_search_cleanup", err))
		}
		return nil
	})
}

func (a *App) finishProjectSearch(p *project, generation uint64, matches []core.WorkspaceSearchMatch, err error, indexChanged bool) {
	s := &p.search
	s.running, s.cancel = false, nil
	if err != nil && indexChanged {
		s.fullResync = true
	}
	if generation != s.generation {
		if err != nil && !errors.Is(err, context.Canceled) {
			a.backgroundFailed("workspace_search", p.logError(err))
		}
		if (s.want.openFiles || s.watchReady) && strings.TrimSpace(s.want.text) != "" {
			a.runProjectSearch(p)
		}
		return
	}
	s.loading = false
	if err != nil {
		// log-exempt: 用户取消：当前项目搜索被取消或被新查询替代。
		if errors.Is(err, context.Canceled) {
			return
		}
		s.failed = true
		a.operationFailed("workspace_search", p.logError(err))
		return
	}
	s.matches = matches
	s.pendingMatches = nil
	if !s.want.openFiles {
		a.maybeWarmSearchIndex(p)
	}
}

func (a *App) openSearchResult(p *project, result core.WorkspaceSearchMatch) {
	a.openSearchResultTarget(p, result, false)
}

func (a *App) openSearchResultInRightSplit(p *project, result core.WorkspaceSearchMatch) {
	a.openSearchResultTarget(p, result, true)
}

func (a *App) openSearchResultTarget(p *project, result core.WorkspaceSearchMatch, rightSplit bool) {
	if target, ok := p.search.openTargets[result.Path]; ok {
		line := 0
		if result.Line != nil && *result.Line > 0 {
			line = *result.Line - 1
		}
		col := 0
		if result.Line != nil && len(result.ContentMatchRanges) > 0 {
			col = result.ContentMatchRanges[0].Start
		}
		if d := p.docs.find(target.docID); d != nil && !d.tabless {
			if rightSplit {
				a.openExistingDocumentInRightSplit(p, d, activeEditorGroup(p))
			} else {
				a.selectDocument(p, d.id)
			}
			d.view.GoToNavigation(line, col, false)
			return
		}
		if target.scratch {
			a.openScratch(p, result.Path)
			return
		}
		if target.fullPath != "" {
			if rightSplit {
				a.openFileAtPositionInRightSplit(p, target.fullPath, line, col)
				return
			}
			a.openFileAtPosition(p, target.fullPath, line, col)
			return
		}
		return
	}
	// Defend the adapter boundary even though Core returns workspace-relative paths.
	relative := filepath.FromSlash(result.Path)
	if relative == "" || filepath.IsAbs(relative) {
		a.operationRejected("workspace_search", "invalid_result_path")
		return
	}
	path := filepath.Join(p.root, relative)
	rel, err := filepath.Rel(p.root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		a.operationRejected("workspace_search", "invalid_result_path")
		return
	}
	if result.Line != nil && len(result.ContentMatchRanges) > 0 {
		// The caret goes to the match itself, not only its line.
		if rightSplit {
			a.openFileAtPositionInRightSplit(p, path, *result.Line-1, result.ContentMatchRanges[0].Start)
			return
		}
		a.openFileAtPosition(p, path, *result.Line-1, result.ContentMatchRanges[0].Start)
		return
	}
	line := 0
	if result.Line != nil {
		line = *result.Line
	}
	if rightSplit {
		if line > 0 {
			a.openFileAtPositionInRightSplit(p, path, line-1, 0)
			return
		}
		a.openFileInRightSplit(p, path)
		return
	}
	a.openFileAt(p, path, line)
}

// currentMatches returns pendingMatches while an exclusion presentation update is in flight,
// otherwise the committed matches slice.
func (s *projectSearch) currentMatches() []core.WorkspaceSearchMatch {
	if s.pendingMatches != nil {
		return s.pendingMatches
	}
	return s.matches
}

// expandProjectSearch expands or collapses every file group in the Find in Files tree.
func (a *App) expandProjectSearch(p *project, expanded bool) {
	if a.project != p || p == nil {
		return
	}
	matches := p.search.currentMatches()
	if len(matches) == 0 {
		return
	}
	p.search.collapsed = make(map[string]bool)
	action := "workspace.search.expandAll"
	if !expanded {
		action = "workspace.search.collapseAll"
		for _, m := range matches {
			p.search.collapsed[m.Path] = true
		}
	}
	a.performed(action, surfaceContextMenu)
	a.projectSearchPresentationFor(p, matches, p.search.pendingMatches != nil)
}

// excludeProjectSearchMatch removes the single match at matchIndex from the current Find in Files results.
func (a *App) excludeProjectSearchMatch(p *project, matchIndex int) {
	if a.project != p || p == nil {
		return
	}
	s := &p.search
	if matchIndex < 0 || matchIndex >= len(s.matches) {
		return
	}
	target := s.matches[matchIndex]
	base := s.currentMatches()
	dropIdx := -1
	if s.pendingMatches == nil {
		dropIdx = matchIndex
	} else {
		dropIdx = slices.IndexFunc(base, func(m core.WorkspaceSearchMatch) bool {
			return m.Path == target.Path &&
				((m.Line == nil && target.Line == nil) || (m.Line != nil && target.Line != nil && *m.Line == *target.Line)) &&
				m.Preview == target.Preview &&
				slices.Equal(m.ContentMatchRanges, target.ContentMatchRanges)
		})
	}
	if dropIdx < 0 || dropIdx >= len(base) {
		return
	}
	removedPath := base[dropIdx].Path
	next := slices.Delete(slices.Clone(base), dropIdx, dropIdx+1)
	if !slices.ContainsFunc(next, func(m core.WorkspaceSearchMatch) bool { return m.Path == removedPath }) {
		delete(s.collapsed, removedPath)
	}
	a.applyProjectSearchExclusion(p, next, "")
}

// excludeProjectSearchFile removes all matches in relPath from the current Find in Files results.
func (a *App) excludeProjectSearchFile(p *project, relPath string) {
	if a.project != p || p == nil || relPath == "" {
		return
	}
	s := &p.search
	base := s.currentMatches()
	next := make([]core.WorkspaceSearchMatch, 0, len(base))
	for _, m := range base {
		if m.Path != relPath {
			next = append(next, m)
		}
	}
	if len(next) == len(base) {
		return
	}
	delete(s.collapsed, relPath)
	a.applyProjectSearchExclusion(p, next, relPath)
}

func (a *App) applyProjectSearchExclusion(p *project, next []core.WorkspaceSearchMatch, excludedFile string) {
	s := &p.search
	if s.countCancel != nil {
		s.countCancel()
		s.countCancel = nil
	}
	s.counts = nil
	s.countFailed = false
	s.excludeGen++
	if s.running && s.cancel != nil {
		s.cancel()
	}
	s.excluded = true
	if excludedFile != "" {
		if s.excludedFiles == nil {
			s.excludedFiles = make(map[string]bool)
		}
		s.excludedFiles[excludedFile] = true
	}
	a.performed("workspace.search.exclude", surfaceContextMenu)
	if len(next) == 0 {
		s.matches = nil
		s.pendingMatches = nil
		s.presentation = core.SearchPresentation{}
		s.presentationGeneration++
		s.cursor = nil
		s.next = false
		a.invalidator.Invalidate()
		return
	}
	s.pendingMatches = next
	a.projectSearchPresentationFor(p, next, true)
	a.invalidator.Invalidate()
}

// searchMatchColumn is the one-based column of a content match's first hit, or 0.
func searchMatchColumn(match core.WorkspaceSearchMatch) int {
	if match.Line == nil || len(match.ContentMatchRanges) == 0 {
		return 0
	}
	return match.ContentMatchRanges[0].Start + 1
}

// selectedSingleLineQuery returns the active editor's single-line selection when
// non-empty and within searchSelectionMaxBytes, or "".
func selectedSingleLineQuery(p *project) string {
	if p == nil {
		return ""
	}
	d := p.selectedDocument(p.docs.group)
	if d == nil {
		return ""
	}
	text := d.view.SelectedText()
	if text == "" || len(text) > searchSelectionMaxBytes || strings.ContainsAny(text, "\r\n") {
		return ""
	}
	return text
}

// openFindInFiles shows the Find in Files tool window with the keyboard in its query, and
// replace opens its Replace field too. A selection of one line in the editor becomes the
// query, as in the IDE; otherwise the last query stays. Either way the query ends up
// selected so typing replaces it.
func (a *App) openFindInFiles(p *project, replace bool) {
	if a.searchView.queryEditor == nil {
		a.searchView.queryEditor = text.NewEditor(a.searchView.query.Text())
		a.searchView.query.Bind(a.searchView.queryEditor)
	}
	if text := selectedSingleLineQuery(p); text != "" {
		a.searchView.query.SetText(text)
	}
	a.searchView.queryEditor.SetSelection(text.Range{Start: 0, End: a.searchView.queryEditor.RuneCount()})
	a.reduceChrome(core.SetChromeOpen(itemFind, true))
	if replace {
		if a.searchView.scopeMode == "openFiles" {
			a.searchView.scopeMode = "project"
		}
		a.searchView.replaceOpen = true
	}
	a.searchView.focus = true
	if a.searchView.scopeMode != "openFiles" && a.chrome.isOpen(catalogIndex[itemFind]) {
		a.prepareProjectSearchWarm(p)
	}
}

// openFindInFilesInScope opens Find in Files scoped to exact project-relative paths (such as
// a multi-selection in the project tree), falling back to project-wide Find in Files when empty.
func (a *App) openFindInFilesInScope(p *project, paths []string, replace bool) {
	clean := make([]string, 0, len(paths))
	for _, path := range paths {
		if path != "" {
			clean = append(clean, path)
		}
	}
	if len(clean) == 0 {
		a.openFindInFiles(p, replace)
		return
	}
	display := strings.Join(clean, ", ")
	a.searchView.scopeMode = "custom"
	a.searchView.scope.SetText(display)
	a.searchView.selectedScopePaths = clean
	a.searchView.selectedScopeText = display
	a.openFindInFiles(p, replace)
	a.invalidator.Invalidate()
}
