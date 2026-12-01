package aiwindow

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

const (
	// maxFilterNames is the most models, and the most providers, one filter names: Core refuses
	// more.
	maxFilterNames = 64
	// maxFilterBytes is the longest name or search text one filter holds: Core refuses more.
	maxFilterBytes = 256
)

// outcome keeps the requests that succeeded, those that failed, or both.
type outcome uint8

const (
	outcomeAny outcome = iota
	outcomeSucceeded
	outcomeFailed
)

// usageFilter narrows what the Overview tab sums to the requests of some agents, models and
// providers, to the ones that succeeded or failed, and to those that hold every word of a search.
// The empty model or provider names the requests that name none. A filter is a value: its slices
// are never changed once set, so a read in flight keeps the filter it started with.
type usageFilter struct {
	agents, models, providers []string
	outcome                   outcome
	search                    string
}

// none says the filter keeps every request.
func (f usageFilter) none() bool {
	return len(f.agents) == 0 && len(f.models) == 0 && len(f.providers) == 0 &&
		f.outcome == outcomeAny && strings.TrimSpace(f.search) == ""
}

// count is how many of the filter's parts are set, for the button that clears them.
func (f usageFilter) count() int {
	n := 0
	for _, set := range []bool{len(f.agents) > 0, len(f.models) > 0, len(f.providers) > 0, f.outcome != outcomeAny, strings.TrimSpace(f.search) != ""} {
		if set {
			n++
		}
	}
	return n
}

// key tells one filter from another, for the cache of days that is only good for the filter it
// was read with. A list is written with its length and each name quoted, so a filter on the one
// empty name (the requests that name no provider, or no model) never reads as no filter on it, and
// names holding the separators cannot run into each other.
func (f usageFilter) key() string {
	var b strings.Builder
	for _, names := range [][]string{f.agents, f.models, f.providers} {
		b.WriteString(strconv.Itoa(len(names)))
		for _, name := range names {
			b.WriteByte(':')
			b.WriteString(strconv.Quote(name))
		}
		b.WriteByte('\x01')
	}
	b.WriteByte(byte('0' + f.outcome))
	b.WriteByte('\x01')
	b.WriteString(strings.TrimSpace(f.search))
	return b.String()
}

// failed is what Core's failed filter takes: nil for both, true for the failures, false for the
// successes.
func (f usageFilter) failed() *bool {
	switch f.outcome {
	case outcomeFailed:
		failed := true
		return &failed
	case outcomeSucceeded:
		failed := false
		return &failed
	}
	return nil
}

// applyStats puts the filter on a stats query.
func (f usageFilter) applyStats(q *agents.StatsQuery) {
	q.Agents = f.agents
	q.Models = clipNames(f.models)
	q.Providers = clipNames(f.providers)
	q.Failed = f.failed()
	q.Search = clipText(strings.TrimSpace(f.search))
}

// applyCalls puts the filter on a calls query.
func (f usageFilter) applyCalls(q *agents.CallsQuery) {
	q.Agents = f.agents
	q.Models = clipNames(f.models)
	q.Providers = clipNames(f.providers)
	q.Failed = f.failed()
	q.Search = clipText(strings.TrimSpace(f.search))
}

// clipNames is names cut to what Core accepts: at most maxFilterNames of at most maxFilterBytes.
func clipNames(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(names), maxFilterNames))
	for _, name := range names {
		if len(out) == maxFilterNames {
			break
		}
		out = append(out, clipText(name))
	}
	return out
}

// clipText is text cut to maxFilterBytes at a character boundary.
func clipText(text string) string {
	if len(text) <= maxFilterBytes {
		return text
	}
	cut := maxFilterBytes
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}

// toggled is names with name added, or removed when it is there. It returns a new slice.
func toggled(names []string, name string) []string {
	if i := slices.Index(names, name); i >= 0 {
		return slices.Concat(names[:i:i], names[i+1:])
	}
	return append(slices.Clone(names), name)
}

// filterOptions are the names the filter's menus offer: the models and the providers that
// answered something over the period, most used first.
type filterOptions struct {
	loadState
	// since and until are the bounds the names were read for.
	since, until int64
	models       []string
	providers    []string
}

// optionNames are the models and the providers of summaries grouped by both, most tokens first.
func optionNames(summaries []agents.Summary) (models, providers []string) {
	byModel := map[string]uint64{}
	byProvider := map[string]uint64{}
	for _, summary := range summaries {
		total := sums(summary.Tokens).total()
		byModel[summary.Key.Model] += total
		byProvider[summary.Key.Provider] += total
	}
	return rankedNames(byModel), rankedNames(byProvider)
}

// rankedNames is the keys of used with the most used first, then by name.
func rankedNames(used map[string]uint64) []string {
	names := make([]string, 0, len(used))
	for name := range used {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if used[names[i]] != used[names[j]] {
			return used[names[i]] > used[names[j]]
		}
		return names[i] < names[j]
	})
	return names
}
