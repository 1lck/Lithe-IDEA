package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pacing"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

// everywhereQueryID names the query field so the panel can give it the keyboard
// and the host can tell when a key is typed in it.
var everywhereQueryID = tree.ID(shellPage, "everywhere-query")

// everywhereScopeActions is the index of the Actions tab, which lists commands
// rather than searching the project.
const everywhereScopeActions = 4

// everywhereScopeCount is the number of tabs, everywhereKinds the kinds of names the
// All tab lists (each can be filtered out).
const everywhereScopeCount = 6

var everywhereKinds = []string{"file", "type", "symbol", "content"}

const (
	everywherePageSize = 50
	// everywhereDebounce is the longest wait for another key before a search.
	everywhereDebounce   = 180 * time.Millisecond
	everywhereFileHeight = 24
	everywhereTextHeight = 40
)

type everywhereView struct {
	query       ui.Field
	queryEditor *text.Editor
	open, focus bool
	scope       int
	list        ui.ListState
	// scrolledTo is the selected match the list last scrolled into view, so only a selection
	// that moved scrolls the list.
	scrolledTo int
	// actionList, actionSelected and actionCount are the Actions tab's list (commands.go).
	actionList     ui.ListState
	actionSelected int
	actionCount    int
	// Tests can request zero delay without changing production timing.
	delay time.Duration
	// preview shows the selected result's file below the list; split is the list's
	// height above it and source the read-only view.
	preview bool
	split   ui.SplitterState
	source  sourcePreview
	// filterOpen shows the tab's filter; hiddenKinds are the kinds the All tab leaves
	// out, hiddenPluginProviders are plugin search providers unchecked on All, and
	// the three switches are the Text tab's options.
	filterOpen                   bool
	hiddenKinds                  map[string]bool
	hiddenPluginProviders        map[string]bool
	pluginProviderKey            string
	pluginOverflowOpen           bool
	matchCase, wholeWords, regex bool
	// gesture is Core's double-Shift state (keymap.modifierGestureStep), opaque here.
	gesture                                          json.RawMessage
	includeIgnored, includeGenerated, followSymlinks bool
	actionCache                                      actionMatchCache
}

type actionMatchCache struct {
	valid      bool
	query      string
	candidates []core.ActionSearchCandidate
	indices    []int
	failed     bool
}

// everywhereOptions is what besides the query and the tab decides a search.
type everywhereOptions struct {
	includeIgnored, includeGenerated, followSymlinks bool
	kinds                                            string
	pluginProviderKey                                string
	hiddenPlugins                                    string
	matchCase, wholeWords, regex                     bool
}

// effectiveEverywhereScope returns the active Search Everywhere tab. On the All tab, a
// query starting with "/" opens Actions when it is "/" or matches at least one command
// without a second "/", so path queries like "/api/user/list" still search files and text.
func (a *App) effectiveEverywhereScope() int {
	v := &a.everywhereView
	if v.scope != 0 {
		return v.scope
	}
	query := v.query.Text()
	if !strings.HasPrefix(query, "/") {
		return v.scope
	}
	rest := query[1:]
	if rest == "" {
		return everywhereScopeActions
	}
	if strings.Contains(rest, "/") {
		return v.scope
	}
	if len(a.matchCommands(a.commands(), rest)) > 0 {
		return everywhereScopeActions
	}
	return v.scope
}

// actionQuery is the text the Actions list matches: the query without the "/" that
// asked for commands.
func (v *everywhereView) actionQuery() string {
	return strings.TrimPrefix(v.query.Text(), "/")
}

// resultKinds are the kinds of match a tab asks Core for.
func (v *everywhereView) resultKinds(scope int) []string {
	switch scope {
	case 1:
		return []string{"type"}
	case 2:
		return []string{"file"}
	case 3:
		return []string{"symbol"}
	case 5:
		return []string{"content"}
	case everywhereScopePlugin:
		return nil
	}
	kinds := make([]string, 0, len(everywhereKinds))
	for _, kind := range everywhereKinds {
		if !v.hiddenKinds[kind] {
			kinds = append(kinds, kind)
		}
	}
	return kinds
}

// options is the search options of a tab.
func (v *everywhereView) options(scope int) everywhereOptions {
	o := everywhereOptions{kinds: strings.Join(v.resultKinds(scope), ","), includeIgnored: v.includeIgnored, includeGenerated: v.includeGenerated, followSymlinks: v.followSymlinks}
	if scope == 5 {
		o.matchCase, o.wholeWords, o.regex = v.matchCase, v.wholeWords, v.regex
	}
	return o
}

// filtered reports whether the current tab's filter differs from its default.
func (v *everywhereView) filtered() bool {
	if v.includeIgnored || v.includeGenerated || v.followSymlinks {
		return true
	}
	if v.scope == 5 {
		return v.matchCase || v.wholeWords || v.regex
	}
	for _, kind := range everywhereKinds {
		if v.hiddenKinds[kind] {
			return true
		}
	}
	for _, hidden := range v.hiddenPluginProviders {
		if hidden {
			return true
		}
	}
	return false
}

type everywhereSearch struct {
	query                    string
	scope                    int
	options                  everywhereOptions
	generation               uint64
	cancel                   context.CancelFunc
	running, loading, failed bool
	request                  core.EverywhereSearchRequest
	matches                  []core.WorkspaceSearchMatch
	cursor                   *string
	selected                 int
	done                     <-chan struct{}
	watchAttached            bool
	watchReady               bool
	watchAvailable           bool
	fullResync               bool
	pending                  []string
	// pace is how long a search takes, which is how long typing waits for it.
	pace pacing.Pace
}

// everywhereActionsOnly reports whether Search Everywhere offers only actions in p: a file
// opened on its own has no folder to search. A remote workspace searches the host's folder.
func (p *project) everywhereActionsOnly() bool {
	return p.standalone
}

func (a *App) openEverywhere(p *project) {
	if a.everywhereView.open {
		a.focusEverywhere(p)
		return
	}
	a.openEverywhereWithQuery(p, selectedSingleLineQuery(p))
}

// openEverywhereWithQuery opens Search Everywhere with query prefilled, selected, and focused.
func (a *App) openEverywhereWithQuery(p *project, query string) {
	if p == nil {
		return
	}
	a.everywhereView.open = true
	a.everywhereView.scope = 0
	a.everywhereView.pluginProviderKey = ""
	a.everywhereView.pluginOverflowOpen = false
	a.everywhereView.actionCache = actionMatchCache{}
	if p.everywhereActionsOnly() {
		a.everywhereView.scope = everywhereScopeActions
	}
	if a.everywhereView.queryEditor == nil {
		a.everywhereView.queryEditor = text.NewEditor("")
		a.everywhereView.query.Bind(a.everywhereView.queryEditor)
	}
	a.everywhereView.query.SetText(query)
	a.everywhereView.queryEditor.SetSelection(text.Range{Start: 0, End: a.everywhereView.queryEditor.RuneCount()})
	p.everywhere.selected = 0
	a.focusEverywhere(p)
	if !p.everywhereActionsOnly() {
		a.prepareEverywhereSearchWarm(p)
	}
}

// Apply focus after the opening pointer event has finished assigning focus to
// its toolbar button; otherwise that assignment overwrites the field request.
func (a *App) focusEverywhere(p *project) {
	a.post(func(a *App) {
		if a.project == p && a.everywhereView.open {
			a.everywhereView.focus = true
		}
	})
}

func (a *App) closeEverywhere(p *project) {
	if p == nil {
		return
	}
	s := &p.everywhere
	a.cancelEverywhereSymbols(p)
	a.cancelEverywherePlugins(p)
	p.everywherePlugins.generation++
	p.everywherePlugins.query, p.everywherePlugins.items, p.everywherePlugins.rowItems = "", nil, nil
	st := &p.everywhereSymbols
	st.discoveryRevision++
	st.generation++
	if st.discoveryCancel != nil {
		st.discoveryCancel()
		st.discoveryCancel = nil
	}
	st.discoveryStarted, st.discovering = false, false
	s.generation++
	s.query, s.loading, s.matches, s.cursor = "", false, nil, nil
	st.lspKinds, st.ranked = nil, nil
	if s.cancel != nil {
		s.cancel()
	}
	s.watchAttached = false
	a.releaseSharedWatchIfUnused(p)
	s.watchReady, s.watchAvailable, s.fullResync = false, false, true
	s.pending = nil
	p.search.warmFailedEverywhereInv = nil
	a.everywhereView.open, a.everywhereView.focus = false, false
	a.cancelSearchWarmIfUnused(p)
	a.everywhereView.filterOpen = false
	a.everywhereView.pluginOverflowOpen = false
	a.everywhereView.source.close()
	a.everywhereView.query.SetText("")
	a.everywhereView.actionCache = actionMatchCache{}
}

func (a *App) updateEverywhere(p *project, query string, scope int) {
	v, s := &a.everywhereView, &p.everywhere
	if p.everywhereActionsOnly() {
		scope = everywhereScopeActions
	}
	options := v.options(scope)
	if scope == everywhereScopePlugin {
		options.pluginProviderKey = v.pluginProviderKey
	} else if scope == 0 {
		options.hiddenPlugins = a.everywhereHiddenPluginsKey(p)
	}
	if s.query == query && s.scope == scope && s.options == options {
		return
	}
	s.query, s.scope, s.options = query, scope, options
	s.generation++
	s.matches, s.cursor, s.failed, s.selected = nil, nil, false, 0
	v.list.ScrollTo(0, ui.ListStart)
	if s.cancel != nil {
		s.cancel()
	}
	a.startEverywhereSymbols(p, query, scope)
	a.startEverywherePlugins(p, query, scope, v.pluginProviderKey)
	kinds := v.resultKinds(scope)
	if strings.TrimSpace(query) == "" || scope == everywhereScopeActions || len(kinds) == 0 {
		s.loading = false
		if a.everywhereView.open && !p.everywhereActionsOnly() {
			a.maybeWarmSearchIndex(p)
		}
		return
	}
	openPaths := make([]string, 0, len(p.docs.list))
	for _, doc := range p.docs.list {
		if relative, ok := projectRelative(p.root, doc.path); ok {
			openPaths = append(openPaths, relative)
		}
	}
	s.request = core.EverywhereSearchRequest{Root: p.root, Query: query, PageSize: everywherePageSize, ResultKinds: kinds,
		IncludeGeneratedFileNames: scope != 5, Context: &core.EverywhereSearchContext{OpenPaths: openPaths},
		CaseSensitive: options.matchCase, WholeWords: options.wholeWords, RegularExpression: options.regex,
		IncludeContentRanges: scope == 5 || scope == 0, MaxFileBytes: a.searchPreferences.MaxFileBytes,
		IncludeIgnored: options.includeIgnored, IncludeGenerated: options.includeGenerated, FollowSymlinks: options.followSymlinks,
	}
	s.loading = true
	if !s.watchAttached {
		a.startEverywhereWatch(p)
	}
	if !s.running && s.watchReady {
		a.runEverywhere(p, false)
	}
}

func (a *App) startEverywhereWatch(p *project) {
	s := &p.everywhere
	if s.watchAttached {
		return
	}
	s.watchAttached = true
	if p.search.watch == nil {
		a.startProjectSearchWatch(p)
	} else if p.search.watchReady {
		s.watchReady, s.watchAvailable, s.fullResync = true, p.search.watchAvailable, true
		// The host watch of a remote workspace tells the user itself (remoteWatchUnavailable).
		if !s.watchAvailable && p.remote == nil {
			_, _, err := p.search.watch.state()
			if err != nil {
				a.operationFailed("workspace_search_everywhere_watch", err)
			}
			a.notifyError(i18n.Shared(a.language(), "desktop.everywhere.watchUnavailable"))
		}
	}
}

// The sidebar and popup share one native tree watch. Each keeps its own
// pending batch and cancellation generation while Core owns the index.
func (a *App) applyEverywhereWatch(p *project, ready, available bool, err error, events app.DirectoryChanges) {
	s := &p.everywhere
	if !s.watchAttached || !a.everywhereView.open {
		return
	}
	if ready {
		s.watchReady, s.watchAvailable, s.fullResync = true, available, true
		if err != nil {
			a.operationFailed("workspace_search_everywhere_watch", err)
			a.notifyError(i18n.Shared(a.language(), "desktop.everywhere.watchUnavailable"))
		}
	}
	changed := false
	if events.Resync {
		s.watchReady, s.watchAvailable, s.fullResync = false, false, true
		s.pending = nil
		changed = true
	} else if len(events.Names) > 0 {
		a.queueSearchChanges(&s.pending, &s.fullResync, events.Names)
		changed = true
	}
	if changed {
		a.everywhereOutdated(p)
	}
	if s.watchReady && !s.running && strings.TrimSpace(s.query) != "" {
		a.runEverywhere(p, false)
	}
}

// everywhereOutdated drops the Search Everywhere query running after the folder changed, and
// looks for the folder's languages again; the caller runs the query again.
func (a *App) everywhereOutdated(p *project) {
	s := &p.everywhere
	if !p.everywhereSymbols.discovering {
		p.everywhereSymbols.discoveryStarted = false
		a.discoverEverywhereLanguages(p)
	}
	s.generation++
	if s.cancel != nil {
		s.cancel()
	}
	if strings.TrimSpace(s.query) != "" {
		s.loading = true
	}
}

func (a *App) runEverywhere(p *project, next bool) {
	s := &p.everywhere
	if s.running || !s.watchReady || !a.everywhereView.open || strings.TrimSpace(s.query) == "" {
		return
	}
	request, generation := s.request, s.generation
	waitInv := p.search.warmInvalidated
	snapshots := captureSearchText(p)
	if next {
		if s.cursor == nil {
			return
		}
		request.Cursor = s.cursor
	}
	full, paths := false, []string(nil)
	if !next {
		full, paths = s.fullResync || !s.watchAvailable || p.remoteWatchMisses(request.IncludeGenerated), s.pending
		s.fullResync, s.pending = false, nil
	}
	p.search.indexUsed = true
	ctx, cancel := context.WithCancel(p.ctx)
	s.cancel, s.running, s.loading = cancel, true, true
	s.failed = false
	finished := make(chan struct{})
	s.done = finished
	delay := a.everywhereView.delay
	if delay < 0 {
		delay = searchWait(&s.pace, everywhereDebounce, full)
	}
	kernel := a.kernel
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
					a.finishEverywhere(p, generation, next, core.EverywhereSearchPage{}, ctx.Err(), full)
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
			warmFailed, err = waitWarmInvalidation(operation, waitInv, true)
			if warmFailed {
				full = true
			}
		}
		if err == nil && !next {
			err = synchronizeSearchIndex(operation, kernel, p.root, full, paths)
		}
		var page core.EverywhereSearchPage
		if err == nil {
			page, err = kernel.SearchEverywherePage(operation, request)
		}
		took := time.Since(began)
		return func(a *App) {
			if !next && !full {
				s.pace.Took(took, err == nil)
			}
			if err == nil && !next && generation == s.generation && waitInv != nil && p.search.warmFailedEverywhereInv == waitInv {
				p.search.warmFailedEverywhereInv = nil
				s.fullResync = false
			}
			if generation == s.generation && err == nil {
				s.request = request
				s.request.Cursor = nil
			}
			a.finishEverywhere(p, generation, next, page, err, full || len(paths) > 0)
		}
	})
}

func (a *App) finishEverywhere(p *project, generation uint64, next bool, page core.EverywhereSearchPage, err error, indexChanged bool) {
	s := &p.everywhere
	s.running, s.cancel = false, nil
	if err != nil && indexChanged {
		s.fullResync = true
	}
	if generation != s.generation {
		if err != nil && !errors.Is(err, context.Canceled) {
			a.backgroundFailed("workspace_search_everywhere", p.logError(err))
		}
		if s.watchReady && a.everywhereView.open && strings.TrimSpace(s.query) != "" {
			a.runEverywhere(p, false)
		}
		return
	}
	// Symbols from the language servers and plugin search providers are rebuilt with the Core list on every answer.
	a.everywhereStripSymbols(p)
	a.everywhereStripPluginMatches(p)
	defer func() {
		a.everywhereSymbolsMerge(p)
		a.everywherePluginsMerge(p)
	}()
	s.loading = false
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.failed = true
			a.operationFailed("workspace_search_everywhere", p.logError(err))
		}
		return
	}
	sortEverywherePage(page.Matches)
	if next {
		type identity struct {
			kind, path, symbol string
			line               int
		}
		key := func(match core.WorkspaceSearchMatch) identity {
			id := identity{kind: match.Kind, path: match.Path}
			if match.Line != nil {
				id.line = *match.Line
			}
			if match.SymbolName != nil {
				id.symbol = *match.SymbolName
			}
			return id
		}
		seen := make(map[identity]struct{}, len(s.matches)+len(page.Matches))
		for _, match := range s.matches {
			seen[key(match)] = struct{}{}
		}
		before := len(s.matches)
		for _, match := range page.Matches {
			id := key(match)
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				s.matches = append(s.matches, match)
			}
		}
		if page.NextCursor != nil && ((s.cursor != nil && *page.NextCursor == *s.cursor) || len(s.matches) == before) {
			a.operationFailed("workspace_search_everywhere_page", errors.New("search page did not advance"))
			s.failed, s.cursor = true, nil
			return
		}
	} else {
		s.matches = page.Matches
	}
	s.cursor = page.NextCursor
	a.maybeWarmSearchIndex(p)
}

// sortEverywherePage orders one page by Core's matching degree, highest first. Equal
// degrees keep Core's order, so rows do not jump while the user types; earlier pages
// stay where they are.
func sortEverywherePage(matches []core.WorkspaceSearchMatch) {
	degree := func(m core.WorkspaceSearchMatch) int {
		if m.MatchingDegree == nil {
			return 0
		}
		return *m.MatchingDegree
	}
	sort.SliceStable(matches, func(i, j int) bool { return degree(matches[i]) > degree(matches[j]) })
}
