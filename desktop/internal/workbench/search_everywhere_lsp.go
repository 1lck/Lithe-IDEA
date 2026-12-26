package workbench

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// Search Everywhere also lists the symbols the project's language servers report through
// workspace/symbol. Each server that declares workspaceSymbols is asked with the query, after the
// query has settled; the answers are ranked by Core's workspace.rankNames and joined to the Core
// index's results on the Types, Symbols and All tabs. Type kinds (LSP 5, 10, 11, 23)
// are listed as types; the others as symbols. A match is removed again when the query changes.

const (
	// pluginSemanticWorkspaceSymbols is the operation, featureWorkspaceSymbols the feature a server
	// declares for it, and pluginMethodWorkspaceSymbols the method Core reports the answer under.
	pluginSemanticWorkspaceSymbols = "workspaceSymbols"
	featureWorkspaceSymbols        = "workspaceSymbols"
	pluginMethodWorkspaceSymbols   = "workspace/symbol"
	// everywhereSymbolDelay is how long the query must stay unchanged before the servers are asked.
	everywhereSymbolDelay = 200 * time.Millisecond
	// everywhereSymbolLimit bounds the symbols kept from all servers together.
	everywhereSymbolLimit = 1000
)

// everywhereTypeKinds are the LSP SymbolKind numbers listed on the Types tab: Class, Enum,
// Interface and Struct.
var everywhereTypeKinds = map[int]bool{5: true, 10: true, 11: true, 23: true}

// everywhereSymbolState is the project's workspace/symbol query: its generation, the requests in
// flight, the symbols answered so far and the ranked matches shown.
type everywhereSymbolState struct {
	discoveryRevision uint64
	discoveryStarted  bool
	discovering       bool
	discoveryCancel   context.CancelFunc
	generation        uint64
	query             string
	cancel            context.CancelFunc
	pending           []*semanticPending
	items             []everywhereResolvedSymbol
	itemKeys          map[string]bool
	servers           []string
	ranked            []everywhereRankedSymbol
	// lspKinds maps the key of each match this state added to the Search Everywhere list to
	// the symbol's LSP SymbolKind: the keys let the matches be taken out again before the list
	// is rebuilt, and the kind picks the row's icon.
	lspKinds     map[string]int
	rankRevision uint64
	deadline     *time.Timer
}

// everywhereResolvedSymbol holds only what ranking and display need. Path is
// relative to the captured project root. A negative line means no source range.
type everywhereResolvedSymbol struct {
	core.RankCandidate
	kind int
	line int
	key  string
}

// everywhereRankedSymbol is a workspace symbol turned into a Search Everywhere match, with the
// LSP SymbolKind its server reported. The kind stays in the host, because Core's search result
// contract has no field for it; only the row's icon reads it.
type everywhereRankedSymbol struct {
	match      core.WorkspaceSearchMatch
	symbolKind int
}

// everywhereMatchKey is the identity of a match for de-duplication: path, line and name.
func everywhereMatchKey(path string, line int, name string) string {
	return path + "\x00" + strconv.Itoa(line) + "\x00" + name
}

// startEverywhereSymbols begins a new workspace/symbol query for the project: the previous one is
// cancelled and its answers dropped, and the servers are asked after the debounce if the tab shows
// symbols at all.
func (a *App) startEverywhereSymbols(p *project, query string, scope int) {
	if p == nil {
		return
	}
	st := &p.everywhereSymbols
	a.cancelEverywhereSymbols(p)
	st.generation++
	st.query = query
	st.items, st.itemKeys, st.ranked, st.servers = nil, nil, nil, nil
	st.lspKinds = nil
	// Language servers do not run for a remote workspace yet; its symbols are the ones Core
	// finds in the host's files.
	if strings.TrimSpace(query) == "" || !everywhereShowsSymbols(scope) || a.plugins == nil || p.remote != nil {
		return
	}
	a.discoverEverywhereLanguages(p)
	a.requestEverywhereSymbols(p)
}

// A newly ready server joins the current generation without discarding other answers.
func (a *App) requestEverywhereSymbols(p *project) {
	st := &p.everywhereSymbols
	query := st.query
	servers := a.workspaceSymbolServers(p)
	servers = slices.DeleteFunc(servers, func(server *pluginServer) bool { return slices.Contains(st.servers, server.session.Session.ID) })
	if len(servers) == 0 {
		return
	}
	if st.deadline != nil {
		st.deadline.Stop()
	}
	generation := st.generation
	st.deadline = time.AfterFunc(searchTimeout, func() {
		a.post(func(a *App) {
			if a.project != p || st.generation != generation {
				return
			}
			if len(st.pending) > 0 {
				a.backgroundFailed("workspace_symbols", context.DeadlineExceeded)
			}
			a.cancelEverywhereSymbols(p)
		})
	})
	ctx, cancel := context.WithTimeout(p.ctx, searchTimeout)
	previousCancel := st.cancel
	st.cancel = func() {
		if previousCancel != nil {
			previousCancel()
		}
		cancel()
	}
	var submitted []*semanticPending
	for _, server := range servers {
		st.servers = append(st.servers, server.session.Session.ID)
		pending := &semanticPending{kind: pluginSemanticWorkspaceSymbols, generation: generation, project: p, server: server}
		st.pending = append(st.pending, pending)
		submitted = append(submitted, pending)
		a.semantics.pending = append(a.semantics.pending, pending)
	}
	// The goroutine reads its own copy: the window thread keeps the list as answers arrive.
	pendings := submitted
	plugins := a.plugins
	a.background(p, 0, func(context.Context) func(*App) {
		timer := time.NewTimer(everywhereSymbolDelay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return func(*App) {}
		}
		lspQuery := query
		if split, err := core.NewClient().SymbolSearchQuery(ctx, query); err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				errCopy := err
				a.post(func(a *App) {
					if st.generation == generation {
						a.backgroundFailed("workspace_symbol_query", errCopy)
					}
				})
			}
		} else if split.Member != "" {
			lspQuery = split.Member
		}
		request := core.PluginSemanticRequest{Operation: pluginSemanticWorkspaceSymbols, Query: lspQuery}
		type started struct {
			pending   *semanticPending
			operation string
			err       error
		}
		results := make([]started, 0, len(pendings))
		for _, pending := range pendings {
			if pending.server == nil || pending.server.session == nil {
				continue
			}
			operation, err := plugins.RequestLanguageSession(ctx, pending.server.session, request)
			results = append(results, started{pending: pending, operation: operation, err: err})
		}
		ctxErr := ctx.Err()
		return func(a *App) {
			defer cancel()
			if st.generation != generation {
				return
			}
			for _, result := range results {
				a.semanticRequestStarted(result.pending, result.operation, result.err, ctxErr)
			}
		}
	})
}

// Discover providers once when symbol search is requested, before any file is opened.
func (a *App) discoverEverywhereLanguages(p *project) {
	if p.everywhereSymbols.discoveryStarted || a.plugins == nil || p.remote != nil {
		return
	}
	p.everywhereSymbols.discoveryRevision++
	revision := p.everywhereSymbols.discoveryRevision
	p.everywhereSymbols.discoveryStarted = true
	p.everywhereSymbols.discovering = true
	ctx, cancel := context.WithCancel(p.ctx)
	p.everywhereSymbols.discoveryCancel = cancel
	plugins := a.plugins
	a.background(p, searchTimeout, func(deadline context.Context) func(*App) {
		defer cancel()
		stop := context.AfterFunc(deadline, cancel)
		defer stop()
		sources, sourceErr := plugins.SearchLanguageSources(ctx)
		languages, err := core.NewClient().SearchWorkspaceLanguages(ctx, p.root, sources)
		return func(a *App) {
			if a.project != p || p.everywhereSymbols.discoveryRevision != revision {
				return
			}
			p.everywhereSymbols.discovering = false
			p.everywhereSymbols.discoveryCancel = nil
			if sourceErr != nil {
				a.backgroundFailed("workspace_symbol_sources", sourceErr)
			}
			if err != nil {
				p.everywhereSymbols.discoveryStarted = false
				a.backgroundFailed("workspace_symbol_languages", err)
				return
			}
			if !a.everywhereView.open || !everywhereShowsSymbols(p.everywhere.scope) {
				p.everywhereSymbols.discoveryStarted = false
				return
			}
			for _, language := range languages {
				a.startPluginServer(language)
			}
		}
	})
}

// A server that became available after the query must answer the current search too.
func (a *App) resumeEverywhereSymbols(p *project) {
	if p == nil || a.project != p || !a.everywhereView.open || strings.TrimSpace(p.everywhere.query) == "" {
		return
	}
	if everywhereShowsSymbols(p.everywhere.scope) {
		a.requestEverywhereSymbols(p)
	}
}

// everywhereShowsSymbols reports whether a tab lists symbols: All, Types and Symbols do.
func everywhereShowsSymbols(scope int) bool {
	return scope == 0 || scope == 1 || scope == 3
}

// cancelEverywhereSymbols drops the project's symbol query: its requests are cancelled, and an
// answer that arrives later is ignored because its pending entry is gone.
func (a *App) cancelEverywhereSymbols(p *project) {
	st := &p.everywhereSymbols
	if st.deadline != nil {
		st.deadline.Stop()
		st.deadline = nil
	}
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	for _, pending := range st.pending {
		a.cancelSemantic(pending)
	}
	st.pending = nil
}

// workspaceSymbolServers are the ready language servers of the project that declare workspaceSymbols.
func (a *App) workspaceSymbolServers(p *project) []*pluginServer {
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	var servers []*pluginServer
	for _, server := range a.pluginServers {
		if server != nil && server.project == p && server.isReady() && server.features[featureWorkspaceSymbols] {
			servers = append(servers, server)
		}
	}
	return servers
}

// applyWorkspaceSymbols takes one server's workspace/symbol answer, adds its symbols to the query
// and ranks them all in the background. An answer for a replaced query is dropped.
func (a *App) applyWorkspaceSymbols(pending *semanticPending, event core.BackendEvent, failed bool) {
	p := pending.project
	if p == nil || p != a.project {
		return
	}
	st := &p.everywhereSymbols
	if st.generation != pending.generation {
		return
	}
	st.pending = removePendingEntry(st.pending, pending)
	if failed {
		return
	}
	if len(st.items) >= everywhereSymbolLimit {
		return
	}
	generation, root := st.generation, p.root
	cancel := a.background(p, searchTimeout, func(ctx context.Context) func(*App) {
		symbols, err := core.PluginWorkspaceSymbols(event)
		var items []everywhereResolvedSymbol
		if err == nil {
			items, err = a.resolveWorkspaceSymbols(ctx, root, symbols)
		}
		return func(a *App) {
			if st.generation != generation || errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				a.backgroundFailed("workspace_symbols", err)
				return
			}
			a.addWorkspaceSymbols(p, items)
		}
	})
	previousCancel := st.cancel
	st.cancel = func() {
		if previousCancel != nil {
			previousCancel()
		}
		cancel()
	}
}

// resolveWorkspaceSymbols stops after a full page of distinct project results.
// Invalid URIs and duplicates consume no result slots. No later page can
// contribute once a server alone has supplied the combined result limit.
func (a *App) resolveWorkspaceSymbols(ctx context.Context, root string, symbols []core.WorkspaceSymbol) ([]everywhereResolvedSymbol, error) {
	seen := make(map[string]bool)
	items := make([]everywhereResolvedSymbol, 0, min(len(symbols), everywhereSymbolLimit))
	for page := range slices.Chunk(symbols, everywhereSymbolLimit) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		uris := make([]string, len(page))
		for i, symbol := range page {
			uris[i] = symbol.URI
		}
		paths, err := a.documentPaths(ctx, uris)
		if err != nil {
			return nil, err
		}
		for i, symbol := range page {
			if paths[i] == "" || symbol.Name == "" {
				continue
			}
			path, ok := projectRelative(root, paths[i])
			if !ok {
				continue
			}
			line := -1
			if symbol.Range != nil {
				line = symbol.Range.Start.Line
			}
			key := everywhereMatchKey(path, line, symbol.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, everywhereResolvedSymbol{
				RankCandidate: core.RankCandidate{Name: symbol.Name, Path: path, Container: symbol.ContainerName},
				kind:          symbol.Kind, line: line, key: key,
			})
			if len(items) == everywhereSymbolLimit {
				return items, nil
			}
		}
	}
	return items, nil
}

// addWorkspaceSymbols merges distinct project symbols from the servers and
// ranks an immutable snapshot of the combined result.
func (a *App) addWorkspaceSymbols(p *project, symbols []everywhereResolvedSymbol) {
	st := &p.everywhereSymbols
	if st.itemKeys == nil {
		st.itemKeys = map[string]bool{}
	}
	before := len(st.items)
	for _, symbol := range symbols {
		if len(st.items) >= everywhereSymbolLimit {
			break
		}
		if !st.itemKeys[symbol.key] {
			st.itemKeys[symbol.key] = true
			st.items = append(st.items, symbol)
		}
	}
	if len(st.items) == before {
		return
	}
	items := slices.Clone(st.items)
	st.rankRevision++
	rankRevision := st.rankRevision
	query, generation, kernel := st.query, st.generation, a.kernel
	a.background(p, searchTimeout, func(ctx context.Context) func(*App) {
		candidates := make([]core.RankCandidate, len(items))
		for i, item := range items {
			candidates[i] = item.RankCandidate
		}
		var (
			order []int
			err   error
		)
		if ranker, ok := kernel.(interface {
			RankSymbolNames(context.Context, string, []core.RankCandidate) ([]int, error)
		}); ok {
			order, err = ranker.RankSymbolNames(ctx, query, candidates)
		} else {
			order, err = kernel.RankNames(ctx, query, candidates)
		}
		ranked := everywhereRankedMatches(items, order)
		return func(a *App) {
			if st.generation != generation || st.rankRevision != rankRevision {
				return
			}
			if err != nil {
				a.backgroundFailed("workspace_symbols_rank", err)
				return
			}
			st.ranked = ranked
			a.everywhereSymbolsMerge(p)
		}
	})
}

// removePendingEntry drops one pending request from a list, keeping the order of the rest.
func removePendingEntry(list []*semanticPending, pending *semanticPending) []*semanticPending {
	for i, candidate := range list {
		if candidate == pending {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

// everywhereRankedMatches turns the symbols in Core's ranking order into search matches, each
// keeping its symbol's SymbolKind. A symbol without a range opens its file without moving the
// caret, so its line is left empty.
func everywhereRankedMatches(items []everywhereResolvedSymbol, order []int) []everywhereRankedSymbol {
	matches := make([]everywhereRankedSymbol, 0, len(order))
	for _, index := range order {
		if index < 0 || index >= len(items) {
			continue
		}
		item := items[index]
		kind := "symbol"
		if everywhereTypeKinds[item.kind] {
			kind = "type"
		}
		name := item.Name
		match := core.WorkspaceSearchMatch{Kind: kind, Path: item.Path, Preview: name, SymbolName: &name}
		if item.Container != "" {
			match.Preview = item.Container + "." + name
		}
		if item.line >= 0 {
			line := item.line + 1
			match.Line = &line
		}
		matches = append(matches, everywhereRankedSymbol{match: match, symbolKind: item.kind})
	}
	return matches
}

// everywhereStripSymbols takes the symbol matches out of the list, before a Core answer rebuilds it.
func (a *App) everywhereStripSymbols(p *project) {
	st := &p.everywhereSymbols
	if len(st.lspKinds) == 0 {
		return
	}
	s := &p.everywhere
	kept := s.matches[:0:0]
	for _, match := range s.matches {
		if _, added := st.lspKinds[everywhereMatchOf(match)]; !added {
			kept = append(kept, match)
		}
	}
	s.matches = kept
	st.lspKinds = nil
}

// everywhereSymbolsMerge appends the ranked symbols of the tab to the list, skipping any the Core
// index already lists, and keeps the list within its limit.
func (a *App) everywhereSymbolsMerge(p *project) {
	if p == nil {
		return
	}
	st := &p.everywhereSymbols
	s := &p.everywhere
	a.everywhereStripSymbols(p)
	if st.generation == 0 || strings.TrimSpace(st.query) == "" || strings.TrimSpace(s.query) != strings.TrimSpace(st.query) {
		return
	}
	seen := make(map[string]bool, len(s.matches))
	for _, match := range s.matches {
		seen[everywhereMatchOf(match)] = true
	}
	for _, ranked := range st.ranked {
		match := ranked.match
		// The tab's kinds, which on All leave out what its filter unticked.
		if !slices.Contains(strings.Split(s.options.kinds, ","), match.Kind) {
			continue
		}
		key := everywhereMatchOf(match)
		if seen[key] {
			continue
		}
		seen[key] = true
		if st.lspKinds == nil {
			st.lspKinds = map[string]int{}
		}
		st.lspKinds[key] = ranked.symbolKind
		s.matches = append(s.matches, match)
	}
}

// everywhereMatchOf is the de-duplication key of a match: its path, line and name.
func everywhereMatchOf(match core.WorkspaceSearchMatch) string {
	line := -1
	if match.Line != nil {
		line = *match.Line - 1
	}
	name := ""
	if match.SymbolName != nil {
		name = *match.SymbolName
	}
	return everywhereMatchKey(match.Path, line, name)
}

// Loading indicators reflect provider discovery, startup and pending symbol answers.
func (a *App) everywhereSymbolsLoading(p *project) bool {
	if !everywhereShowsSymbols(p.everywhere.scope) {
		return false
	}
	if p.everywhereSymbols.discovering || len(p.everywhereSymbols.pending) > 0 {
		return true
	}
	a.pluginServerMu.Lock()
	defer a.pluginServerMu.Unlock()
	for _, preparation := range a.pluginServerPreparations {
		if preparation.project == p {
			return true
		}
	}
	for _, server := range a.pluginServers {
		if server != nil && server.project == p && server.state == "starting" {
			return true
		}
	}
	return false
}
