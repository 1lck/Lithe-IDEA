package workbench

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

const (
	// everywhereScopePlugin identifies a dynamically registered plugin Search Everywhere tab.
	everywhereScopePlugin = 6
	// maxVisiblePluginTabs caps inline plugin tabs in Search Everywhere's header; extras fold into an overflow popover.
	maxVisiblePluginTabs = 1
	// everywherePluginMatchKind distinguishes plugin-contributed matches in p.everywhere.matches.
	everywherePluginMatchKind = "plugin"
)

// pluginSearchSource abstracts pluginservice.Service for Search Everywhere provider queries.
type pluginSearchSource interface {
	SearchProviders(root string) []pluginservice.SearchProviderInfo
	QuerySearchProvider(ctx context.Context, root, providerKey, query string, limit int, locale string) ([]pluginservice.SearchProviderItem, error)
	ActivateSearchItem(ctx context.Context, root string, item pluginservice.SearchProviderItem) error
}

// everywherePluginState tracks in-flight plugin search queries and decoded results for one project.
type everywherePluginState struct {
	generation   uint64
	query        string
	scope        int
	providerKey  string
	cancel       context.CancelFunc
	pendingCount int
	items        []pluginservice.SearchProviderItem
	// rowItems maps each synthetic match key currently in p.everywhere.matches back to its
	// host-owned SearchProviderItem so rendering and activation never trust untrusted UI data.
	rowItems map[string]pluginservice.SearchProviderItem
}

func (a *App) everywherePluginSource() pluginSearchSource {
	if a.searchPluginSource != nil {
		return a.searchPluginSource
	}
	if a.plugins == nil {
		return nil
	}
	return a.plugins
}

// everywherePluginProviders returns active search providers for p in deterministic order.
// Remote workspaces are excluded until remote plugin execution is supported.
func (a *App) everywherePluginProviders(p *project) []pluginservice.SearchProviderInfo {
	if p == nil || p.remote != nil {
		return nil
	}
	source := a.everywherePluginSource()
	if source == nil {
		return nil
	}
	return source.SearchProviders(p.root)
}

// visibleEverywherePluginTabs partitions providers into up to maxVisible inline tabs
// and any remaining overflow tabs. If an active plugin tab would be in overflow, it is
// promoted into the last visible slot so the active tab is always directly visible.
func visibleEverywherePluginTabs(
	providers []pluginservice.SearchProviderInfo,
	pluginActive bool,
	activeKey string,
	maxVisible int,
) (visible, overflow []pluginservice.SearchProviderInfo) {
	if len(providers) <= maxVisible {
		return providers, nil
	}
	activeIdx := -1
	if pluginActive {
		for i, prov := range providers {
			if prov.Key == activeKey {
				activeIdx = i
				break
			}
		}
	}
	visible = make([]pluginservice.SearchProviderInfo, 0, maxVisible)
	overflow = make([]pluginservice.SearchProviderInfo, 0, len(providers)-maxVisible)
	if activeIdx >= maxVisible {
		visible = append(visible, providers[:maxVisible-1]...)
		visible = append(visible, providers[activeIdx])
		overflow = append(overflow, providers[maxVisible-1:activeIdx]...)
		overflow = append(overflow, providers[activeIdx+1:]...)
		return visible, overflow
	}
	visible = append(visible, providers[:maxVisible]...)
	overflow = append(overflow, providers[maxVisible:]...)
	return visible, overflow
}

func (a *App) everywhereHiddenPluginsKey(p *project) string {
	v := &a.everywhereView
	if len(v.hiddenPluginProviders) == 0 {
		return ""
	}
	providers := a.everywherePluginProviders(p)
	hidden := make([]string, 0, len(providers))
	for _, prov := range providers {
		if prov.IncludeInAll && v.hiddenPluginProviders[prov.Key] {
			hidden = append(hidden, prov.Key)
		}
	}
	sort.Strings(hidden)
	return strings.Join(hidden, ",")
}

func (a *App) cancelEverywherePlugins(p *project) {
	if p == nil {
		return
	}
	st := &p.everywherePlugins
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.pendingCount = 0
}

func (a *App) startEverywherePlugins(p *project, query string, scope int, providerKey string) {
	if p == nil {
		return
	}
	st := &p.everywherePlugins
	a.cancelEverywherePlugins(p)
	st.generation++
	st.query = query
	st.scope = scope
	st.providerKey = providerKey
	st.items = nil
	st.rowItems = nil
	if strings.TrimSpace(query) == "" || p.remote != nil {
		return
	}
	source := a.everywherePluginSource()
	if source == nil {
		return
	}
	providers := source.SearchProviders(p.root)
	if len(providers) == 0 {
		return
	}
	var targets []pluginservice.SearchProviderInfo
	switch scope {
	case 0:
		for _, prov := range providers {
			if prov.IncludeInAll && !a.everywhereView.hiddenPluginProviders[prov.Key] {
				targets = append(targets, prov)
			}
		}
	case everywhereScopePlugin:
		for _, prov := range providers {
			if prov.Key == providerKey {
				targets = append(targets, prov)
				break
			}
		}
	default:
		return
	}
	if len(targets) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	st.cancel = cancel
	st.pendingCount = len(targets)
	generation := st.generation
	delay := a.everywhereView.delay
	if delay < 0 {
		delay = everywhereSymbolDelay
	}
	locale := a.language().Code()
	root := p.root
	a.background(p, 0, func(context.Context) func(*App) {
		defer cancel()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return func(a *App) {
					if st.generation == generation {
						st.pendingCount = 0
						st.cancel = nil
					}
				}
			}
		}
		var (
			mu      sync.Mutex
			results []pluginservice.SearchProviderItem
			errs    []error
			wg      sync.WaitGroup
		)
		for _, target := range targets {
			wg.Add(1)
			go func(prov pluginservice.SearchProviderInfo) {
				defer wg.Done()
				items, err := source.QuerySearchProvider(ctx, root, prov.Key, query, everywherePageSize, locale)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					errs = append(errs, err)
					return
				}
				results = append(results, items...)
			}(target)
		}
		wg.Wait()
		return func(a *App) {
			if st.generation != generation {
				return
			}
			st.pendingCount = 0
			st.cancel = nil
			for _, err := range errs {
				// log-exempt: 用户取消：输入变更或关闭全局搜索时主动取消旧查询。
				if errors.Is(err, context.Canceled) {
					continue
				}
				a.backgroundFailed("workspace_search_provider", err)
			}
			sort.SliceStable(results, func(i, j int) bool {
				return results[i].Item.MatchingDegree > results[j].Item.MatchingDegree
			})
			st.items = results
			a.everywherePluginsMerge(p)
		}
	})
}

func everywherePluginMatchID(providerKey, itemID string) string {
	return providerKey + "\x00" + itemID
}

func everywherePluginMatchKey(match core.WorkspaceSearchMatch) string {
	if match.Kind != everywherePluginMatchKind {
		return ""
	}
	if match.SourceLine != nil {
		return *match.SourceLine
	}
	return ""
}

func (a *App) everywhereStripPluginMatches(p *project) {
	st := &p.everywherePlugins
	if len(st.rowItems) == 0 {
		return
	}
	s := &p.everywhere
	kept := s.matches[:0:0]
	for _, match := range s.matches {
		if match.Kind != everywherePluginMatchKind {
			kept = append(kept, match)
		}
	}
	s.matches = kept
	st.rowItems = nil
}

func (a *App) everywherePluginsMerge(p *project) {
	if p == nil {
		return
	}
	st := &p.everywherePlugins
	s := &p.everywhere
	a.everywhereStripPluginMatches(p)
	if st.generation == 0 || strings.TrimSpace(st.query) == "" || strings.TrimSpace(s.query) != strings.TrimSpace(st.query) {
		return
	}
	if s.scope != 0 && s.scope != everywhereScopePlugin {
		return
	}
	if len(st.items) == 0 {
		return
	}
	st.rowItems = make(map[string]pluginservice.SearchProviderItem, len(st.items))
	for _, entry := range st.items {
		rowKey := everywherePluginMatchID(entry.ProviderKey, entry.Item.ID)
		st.rowItems[rowKey] = entry
		title := entry.Item.Title
		degree := entry.Item.MatchingDegree
		keyCopy := rowKey
		match := core.WorkspaceSearchMatch{
			Kind:            everywherePluginMatchKind,
			Path:            entry.Item.Target.Path,
			Preview:         entry.Item.Subtitle,
			SymbolName:      &title,
			Line:            entry.Item.Target.Line,
			SourceLine:      &keyCopy,
			MatchingDegree:  &degree,
			NameMatchRanges: entry.Item.NameMatchRanges,
		}
		s.matches = append(s.matches, match)
	}
	sortEverywherePage(s.matches)
}

func (a *App) everywherePluginsLoading(p *project) bool {
	if p == nil {
		return false
	}
	return p.everywherePlugins.pendingCount > 0
}

// everywhereRefreshPluginTabs re-evaluates Search Everywhere when a plugin registers or
// disposes a search provider while the popup is open.
func (a *App) everywhereRefreshPluginTabs(root string) {
	if a == nil {
		return
	}
	a.post(func(a *App) {
		p := a.project
		if p == nil || p.root != root || !a.everywhereView.open {
			return
		}
		v := &a.everywhereView
		if v.scope == everywhereScopePlugin {
			providers := a.everywherePluginProviders(p)
			stillPresent := slices.ContainsFunc(providers, func(prov pluginservice.SearchProviderInfo) bool {
				return prov.Key == v.pluginProviderKey
			})
			if !stillPresent {
				v.scope = 0
				v.pluginProviderKey = ""
			}
		}
		// Force updateEverywhere to re-run against the updated provider list on the next frame.
		p.everywhere.scope = -1
	})
}

// openEverywhereResult opens either a built-in search match or a plugin-contributed item.
func (a *App) openEverywhereResult(p *project, result core.WorkspaceSearchMatch) {
	if result.Kind != everywherePluginMatchKind {
		a.openSearchResult(p, result)
		return
	}
	item, ok := p.everywherePlugins.rowItems[everywherePluginMatchKey(result)]
	if !ok {
		return
	}
	switch item.Item.Target.Kind {
	case "file":
		full, valid := everywhereResultPath(p, result)
		if !valid {
			a.operationRejected("workspace_search", "invalid_result_path")
			return
		}
		if item.Item.Target.Line != nil && item.Item.Target.Column != nil {
			a.openFileAtPosition(p, full, *item.Item.Target.Line-1, *item.Item.Target.Column-1)
			return
		}
		line := 0
		if item.Item.Target.Line != nil {
			line = *item.Item.Target.Line
		}
		a.openFileAt(p, full, line)
	case "function":
		source := a.everywherePluginSource()
		if source == nil {
			return
		}
		root := p.root
		a.background(p, 0, func(ctx context.Context) func(*App) {
			err := source.ActivateSearchItem(ctx, root, item)
			return func(a *App) {
				if err != nil {
					// log-exempt: 用户取消：关闭项目或主动取消激活请求不视为失败。
					if errors.Is(err, context.Canceled) {
						return
					}
					a.operationFailed("workspace_search_provider_activate", err)
					a.notifyError(i18n.Shared(a.language(), "desktop.everywhere.pluginProviderFailed"))
				}
			}
		})
	}
}

// cycleEverywhereScope advances Search Everywhere's active tab across built-in tabs
// and every currently registered plugin search provider tab.
func (a *App) cycleEverywhereScope(p *project, step int) {
	type tabTarget struct {
		scope       int
		providerKey string
	}
	providers := a.everywherePluginProviders(p)
	tabs := make([]tabTarget, 0, everywhereScopeCount+len(providers))
	for i := 0; i < everywhereScopeCount; i++ {
		tabs = append(tabs, tabTarget{scope: i})
	}
	for _, prov := range providers {
		tabs = append(tabs, tabTarget{scope: everywhereScopePlugin, providerKey: prov.Key})
	}
	v := &a.everywhereView
	current := 0
	for i, tab := range tabs {
		if tab.scope == v.scope && (tab.scope != everywhereScopePlugin || tab.providerKey == v.pluginProviderKey) {
			current = i
			break
		}
	}
	next := (current + step + len(tabs)) % len(tabs)
	v.scope = tabs[next].scope
	v.pluginProviderKey = tabs[next].providerKey
}

// everywherePluginRowSubtitle formats the right-hand secondary label for a plugin item.
func everywherePluginRowSubtitle(item pluginservice.SearchProviderItem) string {
	parts := make([]string, 0, 2)
	if item.Item.Subtitle != "" {
		parts = append(parts, item.Item.Subtitle)
	}
	if item.Item.Target.Kind == "file" && item.Item.Target.Path != "" {
		loc := item.Item.Target.Path
		if item.Item.Target.Line != nil {
			loc += ":" + strconv.Itoa(*item.Item.Target.Line)
		}
		parts = append(parts, loc)
	}
	return strings.Join(parts, "  ")
}
