package settingswindow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/marketplace"
	"github.com/vivaui/viva/ui"
)

type marketStatus uint8

const (
	marketIdle marketStatus = iota
	marketLoading
	marketReady
	marketFailed
)

// marketStaleAfter is how old the shown plugins may be when the page is entered again or the
// window raised before the page reads them again in the background.
const marketStaleAfter = time.Minute

// marketResult is one finished fetch of an index.
type marketResult struct {
	snapshot marketplace.Snapshot
	// failures are the sources an aggregate could not read; the others still show.
	failures []marketFailure
	// backgroundErrors are remote errors from sources that fell back to local data.
	backgroundErrors []error
}

// marketFailure is one source the aggregate could not read, named by its index URL or label.
type marketFailure struct {
	name string
	err  error
}

// marketRun is one source's fetch as the page's effect runs it.
type marketRun func(context.Context) (marketResult, error)

// marketplaceState is owned by the settings window. Each source's fetch is a page Effect
// keyed by the request's number: a new request, a switch of source or leaving the page
// stops declaring or re-keys the effect, which cancels the fetch, and a result that
// arrives after that is dropped. Only the window thread reads or writes the fields.
type marketplaceState struct {
	fetch           func(context.Context) (marketplace.Snapshot, error)
	official        func(context.Context) (marketplace.Snapshot, error)
	bundled         []core.MarketplacePlugin
	bundledIndex    map[string]int // initial official rows, retained for the local alternative
	installed       func(context.Context) (marketplace.Snapshot, error)
	reportDiscarded func(error)
	source          int
	// custom are the index URLs the user added, in the order they were added; customFetch reads one.
	custom      []string
	customFetch func(context.Context, string) (marketplace.Snapshot, error)
	// failures are the sources the last aggregate could not read.
	failures []marketFailure
	// backgroundErrors are fallback errors waiting to be reported once on the window thread.
	backgroundErrors []error
	// sort is the order the list shows the plugins in when no search ranks them: one of the
	// marketSort constants. sorted is the visible rows in that order, kept for sortedFrom, the
	// visible rows it was made from, so the order is worked out once per catalog or search.
	sort       int
	sorted     []int
	sortedFrom []int
	// effects are the fetches of the sources: community, official, installed, the custom ones and
	// the aggregate of all of them last. runs are what they run, captured when they were built.
	effects []*ui.EffectState[marketResult, int]
	runs    []marketRun
	// request is the number of the fetch that is out or was last taken; active says one is
	// wanted, which is true from start until the page closes or the result is taken.
	request  int
	active   bool
	status   marketStatus
	snapshot marketplace.Snapshot
	// fetched is when the shown plugins were read. quiet says the fetch out is a refresh of
	// them: status stays marketReady, they stay shown, and a failure keeps them. now is the
	// clock, time.Now outside tests.
	fetched  time.Time
	quiet    bool
	now      func() time.Time
	selected string
	// linked is the plugin a lithe://plugins/ link asked for. While it is the selected one it
	// stays selected when an index arrives without it, and the detail says the store has no such
	// plugin instead of quietly showing another.
	linked string
	// index is rebuilt only when a new catalog arrives, not on every drag frame.
	index  map[string]int
	err    error
	search marketplaceSearch
	// list is the plugin list's state; its rows are the search's visible plugins, and
	// shown the plugin the list last showed as chosen.
	list  ui.ListState
	shown shownChoice
}

// shownChoice is the item a list last showed as chosen and the row it was on.
type shownChoice struct {
	id  string
	row int
}

// update chooses row, the one that shows item id, or none when it is negative. A list keeps its
// choice by row number, so it is chosen again when the rows change under it, as a filter does.
// It changes nothing while neither changed: the list may hold a row the user has just clicked.
func (c *shownChoice) update(list *ui.ListState, id string, row int) {
	next := shownChoice{id: id, row: row}
	if *c == next {
		return
	}
	*c = next
	list.Select(row)
	if row >= 0 {
		list.ScrollIntoView(row)
	}
}

func newMarketplaceState(fetch func(context.Context) (marketplace.Snapshot, error)) *marketplaceState {
	m := &marketplaceState{fetch: fetch, now: time.Now}
	m.buildEffects()
	m.list.Key, m.list.Label = m.listKey, m.listLabel
	m.search.bind()
	return m
}

// The orders the marketplace list offers. Core sorts the index by name; the other order is
// the newest release first.
const (
	marketSortName = iota
	marketSortUpdated
)

// rows are the indexes of the plugins the list shows, in the order it shows them: what the
// search finds, ranked by the search while it has a query, otherwise in the chosen order.
func (m *marketplaceState) rows() []int {
	visible := m.search.visible()
	ranked := m.search.rank != nil && !m.search.empty && m.search.known
	if m.sort != marketSortUpdated || ranked || len(visible) == 0 {
		return visible
	}
	if sameRows(m.sortedFrom, visible) {
		return m.sorted
	}
	sorted := slices.Clone(visible)
	plugins := m.snapshot.Index.Plugins
	// ISO dates compare as text; a plugin without a date goes last.
	slices.SortStableFunc(sorted, func(a, b int) int {
		if plugins[a].Unreviewed != plugins[b].Unreviewed {
			// A new release must not lift an unreviewed plugin over the reviewed ones.
			if plugins[b].Unreviewed {
				return -1
			}
			return 1
		}
		return strings.Compare(plugins[b].LatestReleaseDate, plugins[a].LatestReleaseDate)
	})
	m.sorted, m.sortedFrom = sorted, visible
	return sorted
}

// sameRows reports whether a and b are the same slice, not only equal ones: the search hands
// out a new slice whenever what it lists changes.
func sameRows(a, b []int) bool {
	return len(a) == len(b) && len(a) > 0 && &a[0] == &b[0]
}

// listKey names the row i by the plugin it lists, so the row keeps its identity while a
// search or the order moves it.
func (m *marketplaceState) listKey(i int) int {
	if rows := m.rows(); i >= 0 && i < len(rows) {
		return rows[i]
	}
	return i
}

// listLabel is the name of the plugin row i lists: what assistive technology reads and what
// typing the first letters of a name finds.
func (m *marketplaceState) listLabel(i int) string {
	if rows := m.rows(); i >= 0 && i < len(rows) {
		return m.snapshot.Index.Plugins[rows[i]].Name
	}
	return ""
}

// buildEffects makes the effects of the current sources. It runs when the page is made and when
// the custom sources change; a source's effect is keyed by its index, which the list fixes.
func (m *marketplaceState) buildEffects() {
	m.runs = m.sourceRuns()
	m.effects = make([]*ui.EffectState[marketResult, int], len(m.runs))
	for index := range m.runs {
		run := m.runs[index]
		m.effects[index] = ui.NewEffect[marketResult, int](func(ctx context.Context) (marketResult, error) {
			result, err := run(ctx)
			// A fetch that failed after its context was canceled is discarded with the
			// rest of its result, so the failure is reported here or not at all.
			if ctx.Err() != nil && err != nil && !errors.Is(err, context.Canceled) && m.reportDiscarded != nil {
				m.reportDiscarded(err)
			}
			return result, err
		})
	}
}

// sourceRuns are the runs of every source in index order: the three fixed ones, the custom ones,
// then the aggregate of every source that can be read.
func (m *marketplaceState) sourceRuns() []marketRun {
	single := func(fetch func(context.Context) (marketplace.Snapshot, error)) marketRun {
		if fetch == nil {
			return func(context.Context) (marketResult, error) {
				return marketResult{}, errors.New("marketplace source is not available")
			}
		}
		return func(ctx context.Context) (marketResult, error) {
			snapshot, err := fetch(ctx)
			return marketResult{snapshot: snapshot}, err
		}
	}
	runs := []marketRun{single(m.fetch), single(m.official), single(m.installed)}
	// The aggregate reads community first, so its plugins win a duplicate, then official, then the
	// custom sources. An empty name stands for community, which the page labels itself.
	named := []namedRun{{name: "", run: single(m.fetch)}}
	if len(m.bundled) != 0 {
		local := marketResult{snapshot: marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: m.bundled}}}
		bundles := namedRun{name: "official", run: func(context.Context) (marketResult, error) { return local, nil }}
		if m.official != nil {
			remote := runs[1]
			runs[1] = func(ctx context.Context) (marketResult, error) {
				result, err := remote(ctx)
				if err != nil {
					return result, err
				}
				// Keep the validated listing (including release history and download
				// provenance) first. The detail offers the local ZIP separately.
				listing := namedRun{run: func(context.Context) (marketResult, error) { return result, nil }}
				merged, err := aggregateRun([]namedRun{listing, bundles})(ctx)
				result.snapshot.Index.Plugins = merged.snapshot.Index.Plugins
				return result, err
			}
			named = append(named, namedRun{name: "official", run: func(ctx context.Context) (marketResult, error) {
				result, err := remote(ctx)
				if err != nil {
					if ctx.Err() != nil || errors.Is(err, context.Canceled) {
						return marketResult{}, err
					}
					// Keep bundled official plugins visible without raising a source-unavailable
					// banner, while still surfacing the remote failure for logging.
					return marketResult{snapshot: local.snapshot, backgroundErrors: []error{err}}, nil
				}
				listing := namedRun{run: func(context.Context) (marketResult, error) { return result, nil }}
				merged, mergeErr := aggregateRun([]namedRun{listing, bundles})(ctx)
				if mergeErr != nil {
					return marketResult{}, mergeErr
				}
				return merged, nil
			}})
		} else {
			named = append(named, bundles)
		}
	} else if m.official != nil {
		named = append(named, namedRun{name: "official", run: runs[1]})
	}
	for _, url := range m.custom {
		run := single(nil)
		if m.customFetch != nil {
			fetch, index := m.customFetch, url
			run = single(func(ctx context.Context) (marketplace.Snapshot, error) { return fetch(ctx, index) })
		}
		runs = append(runs, run)
		named = append(named, namedRun{name: url, run: run})
	}
	runs = append(runs, aggregateRun(named))
	return runs
}

// namedRun is a source an aggregate reads, with the name its failure is reported under.
type namedRun struct {
	name string
	run  marketRun
}

// aggregateRun reads every source concurrently and merges their plugins by ID, the first source
// in the list winning a duplicate. Unreviewed plugins come last and never win one. A source that
// fails is reported on its own and the others still show; the aggregate fails only when none of
// them could be read.
func aggregateRun(sources []namedRun) marketRun {
	return func(ctx context.Context) (marketResult, error) {
		type outcome struct {
			result marketResult
			err    error
		}
		outcomes := make([]outcome, len(sources))
		if len(sources) == 1 {
			outcomes[0].result, outcomes[0].err = sources[0].run(ctx)
		} else if len(sources) > 1 {
			var wg sync.WaitGroup
			wg.Add(len(sources))
			for i, source := range sources {
				go func(index int, run marketRun) {
					defer wg.Done()
					outcomes[index].result, outcomes[index].err = run(ctx)
				}(i, source.run)
			}
			wg.Wait()
		}

		seen := map[string]bool{}
		var plugins, unreviewed []core.MarketplacePlugin
		var failures []marketFailure
		var backgroundErrors []error
		read := 0
		for i, source := range sources {
			out := outcomes[i]
			if out.err != nil {
				failures = append(failures, marketFailure{name: source.name, err: out.err})
				continue
			}
			read++
			failures = append(failures, out.result.failures...)
			backgroundErrors = append(backgroundErrors, out.result.backgroundErrors...)
			for _, plugin := range out.result.snapshot.Index.Plugins {
				if plugin.Unreviewed {
					unreviewed = append(unreviewed, plugin)
				} else if !seen[plugin.ID] {
					seen[plugin.ID] = true
					plugins = append(plugins, plugin)
				}
			}
		}
		for _, plugin := range unreviewed {
			if !seen[plugin.ID] {
				seen[plugin.ID] = true
				plugins = append(plugins, plugin)
			}
		}
		if read == 0 && len(failures) > 0 {
			return marketResult{failures: failures, backgroundErrors: backgroundErrors}, failures[0].err
		}
		return marketResult{
			snapshot:         marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: plugins}},
			failures:         failures,
			backgroundErrors: backgroundErrors,
		}, nil
	}
}

// bundledListing is the listing of the plugin this client ships under id, whichever source is
// shown, and whether it ships one.
func (m *marketplaceState) bundledListing(id string) (core.MarketplacePlugin, bool) {
	for i := range m.bundled {
		if m.bundled[i].ID == id {
			return m.bundled[i], true
		}
	}
	return core.MarketplacePlugin{}, false
}

// aggregateSource is the index of the aggregate of every source, after the custom ones.
func (m *marketplaceState) aggregateSource() int { return marketFixedSources + len(m.custom) }

// sourceCount is how many sources the page offers, the aggregate included.
func (m *marketplaceState) sourceCount() int { return m.aggregateSource() + 1 }

// setCustom replaces the custom sources and rebuilds their effects. The one the user had chosen
// stays chosen when it still exists; otherwise the page starts again from community.
func (m *marketplaceState) setCustom(urls []string) {
	m.close()
	m.custom = append([]string(nil), urls...)
	m.buildEffects()
	if m.source >= m.sourceCount() {
		m.source = 0
	}
	m.selected, m.snapshot, m.index, m.err, m.failures, m.backgroundErrors = "", marketplace.Snapshot{}, nil, nil, nil, nil
}

// marketFixedSources is the number of sources that are not user-added: community, official and installed.
const marketFixedSources = 3

// fetchOf reports whether a source can be read, through the fetch the source reads from.
func (m *marketplaceState) fetchOf(source int) func(context.Context) (marketplace.Snapshot, error) {
	switch {
	case source == 1:
		return m.official
	case source == 2:
		return m.installed
	case source >= marketFixedSources && source < m.aggregateSource():
		if m.customFetch == nil {
			return nil
		}
		return func(ctx context.Context) (marketplace.Snapshot, error) {
			return m.customFetch(ctx, m.custom[source-marketFixedSources])
		}
	case source == m.aggregateSource():
		return m.fetch
	}
	return m.fetch
}

// start asks for the selected source's index.
func (m *marketplaceState) start() {
	if m.fetchOf(m.source) == nil || m.status == marketLoading {
		return
	}
	m.request++
	if m.source == 1 && len(m.bundled) != 0 {
		// Show the pinned rows before the remote request even starts. A failed
		// refresh is logged but cannot take the offline install action away.
		if m.status != marketReady {
			m.apply(marketplace.Snapshot{Index: core.MarketplaceIndex{Plugins: m.bundled}}, nil)
			m.bundledIndex = m.index
		}
		m.active, m.quiet = true, true
		return
	}
	m.status, m.active, m.quiet = marketLoading, true, false
}

// refreshIfStale reads the shown source again in the background when its plugins were read
// more than marketStaleAfter ago. They stay shown while it runs and when it fails.
func (m *marketplaceState) refreshIfStale() {
	if m.status != marketReady || m.active || m.fetchOf(m.source) == nil || m.now().Sub(m.fetched) < marketStaleAfter {
		return
	}
	m.request++
	m.active, m.quiet = true, true
}

func (m *marketplaceState) chooseSource(source int) {
	if source == m.source || (source == 1 && m.official == nil) || (source == 2 && m.installed == nil) || source < 0 || source >= m.sourceCount() {
		return
	}
	m.close()
	m.source, m.selected, m.snapshot, m.index, m.err, m.failures, m.backgroundErrors = source, "", marketplace.Snapshot{}, nil, nil, nil, nil
	m.start()
}

// linkedSource is the community store, whose plugins lithe://plugins/ links name: the store the
// Lithe website lists.
const linkedSource = 0

// officialSource is the store of the plugins Lithe maintains, those this client ships among them.
const officialSource = 1

// showLinked selects the plugin id of the community store, switching to that store when another
// is shown. The list scrolls to it once its index is shown, even when it was already selected.
func (m *marketplaceState) showLinked(id string) {
	m.chooseSource(linkedSource)
	m.selected, m.linked, m.shown = id, id, shownChoice{}
}

// linkedMissing reports whether the shown index lacks the plugin a link selected.
func (m *marketplaceState) linkedMissing() bool {
	if m.status != marketReady || m.linked == "" || m.selected != m.linked {
		return false
	}
	_, found := m.index[m.linked]
	return !found
}

// close stops wanting the fetch, which cancels it, and forgets what the search found.
func (m *marketplaceState) close() {
	m.active, m.quiet = false, false
	m.status = marketIdle
	m.failures, m.backgroundErrors = nil, nil
	m.search.invalidate()
}

// take applies the finished fetch on the window thread at the start of a paint. ended says a
// fetch finished; kept is the failure of a background refresh, which leaves the plugins it
// refreshed shown.
func (m *marketplaceState) take() (ended bool, kept error) {
	effect := m.effects[m.source]
	result, err, ok := effect.Take()
	if !ok || !m.active {
		return false, nil
	}
	quiet := m.quiet
	m.active, m.quiet = false, false
	if errors.Is(err, context.Canceled) {
		if !quiet {
			m.status = marketIdle
		}
		return false, nil
	}
	if quiet && err != nil {
		return true, err
	}
	m.failures = result.failures
	m.backgroundErrors = result.backgroundErrors
	m.apply(result.snapshot, err)
	return true, nil
}

// declare keeps the wanted fetch alive in the paint.
func (m *marketplaceState) declare() {
	if m.active {
		ui.Effect(m.effects[m.source], m.request)
	}
}

func (m *marketplaceState) apply(snapshot marketplace.Snapshot, err error) {
	m.err = err
	if err != nil {
		m.status = marketFailed
		return
	}
	m.snapshot, m.fetched = snapshot, m.now()
	m.status = marketReady
	m.search.setCatalog(snapshot.Index.Plugins)
	m.index = make(map[string]int, len(snapshot.Index.Plugins))
	for i, plugin := range snapshot.Index.Plugins {
		m.index[plugin.ID] = i
	}
	if _, ok := m.index[m.selected]; ok || (m.selected != "" && m.selected == m.linked) {
		return
	}
	m.selected = ""
	if len(snapshot.Index.Plugins) > 0 {
		m.selected = snapshot.Index.Plugins[0].ID
	}
}
