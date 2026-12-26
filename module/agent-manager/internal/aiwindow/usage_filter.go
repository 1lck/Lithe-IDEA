package aiwindow

import (
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// maxFilterNames is the most models, the most providers and the most purposes one filter
	// names: Core refuses more.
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

// usageFilter narrows what the Overview tab sums to the requests of some agents, models, providers
// and purposes, to the ones that succeeded or failed, to those that ran in one folder, and to those
// that hold every word of a search. The empty model, provider or purpose names the requests that
// name none; the empty folder keeps every folder. A filter is a value: its slices are never changed
// once set, so a read in flight keeps the filter it started with.
type usageFilter struct {
	agents, models, providers []string
	// purposes are what the agents' plugins say the requests were for, in their own words.
	purposes []string
	outcome  outcome
	// cwd is the folder the Projects card narrowed the page to, matched by Core as the whole path.
	cwd    string
	search string
}

// none says the filter keeps every request.
func (f usageFilter) none() bool {
	return len(f.agents) == 0 && len(f.models) == 0 && len(f.providers) == 0 && len(f.purposes) == 0 &&
		f.outcome == outcomeAny && f.cwd == "" && strings.TrimSpace(f.search) == ""
}

// byAgentOnly says the filter narrows the requests by agent or not at all. Core counts the messages
// of the sessions by agent, session and time alone, since a message is not a request, so only then
// do its counts belong beside the requests the page shows.
func (f usageFilter) byAgentOnly() bool {
	return len(f.models) == 0 && len(f.providers) == 0 && len(f.purposes) == 0 && f.outcome == outcomeAny && f.cwd == "" &&
		strings.TrimSpace(f.search) == ""
}

// count is how many of the filter's parts are set, for the button that clears them.
func (f usageFilter) count() int {
	n := 0
	for _, set := range []bool{len(f.agents) > 0, len(f.models) > 0, len(f.providers) > 0, len(f.purposes) > 0, f.outcome != outcomeAny, f.cwd != "", strings.TrimSpace(f.search) != ""} {
		if set {
			n++
		}
	}
	return n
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
	q.Purposes = clipNames(f.purposes)
	q.Failed = f.failed()
	q.Cwds = f.cwds()
	q.Search = clipText(strings.TrimSpace(f.search))
}

// cwds is what Core's folder filter takes: the one folder, or nil for every folder.
func (f usageFilter) cwds() []string {
	if f.cwd == "" {
		return nil
	}
	return []string{f.cwd}
}

// applyCalls puts the filter on a calls query.
func (f usageFilter) applyCalls(q *agents.CallsQuery) {
	q.Agents = f.agents
	q.Models = clipNames(f.models)
	q.Providers = clipNames(f.providers)
	q.Purposes = clipNames(f.purposes)
	q.Failed = f.failed()
	q.Cwds = f.cwds()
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

// filterOptions are the names the filter's menus offer: the models, the providers and the purposes
// of the requests over the period, most used first.
type filterOptions struct {
	loadState
	// since and until are the bounds the names were read for.
	since, until int64
	models       []string
	providers    []string
	purposes     []string
}

// optionNames are the models, the providers and the purposes of summaries grouped by model and
// provider and split by purpose, most tokens first.
func optionNames(summaries []agents.Summary) (models, providers, purposes []string) {
	byModel := map[string]uint64{}
	byProvider := map[string]uint64{}
	byPurpose := map[string]uint64{}
	for _, summary := range summaries {
		total := sums(summary.Tokens).total()
		byModel[summary.Key.Model] += total
		byProvider[summary.Key.Provider] += total
		purpose := ""
		if summary.Split != nil {
			purpose = summary.Split.Purpose
		}
		byPurpose[purpose] += total
	}
	return rankedNames(byModel), rankedNames(byProvider), rankedNames(byPurpose)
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
