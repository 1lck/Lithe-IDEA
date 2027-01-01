package sessions

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

const (
	// maxSpeed is the fastest output that is plausible, in tokens per second. More comes from wrong times.
	maxSpeed = 10_000
	// rankedOutput is the output a call needs to count for a median speed. Shorter ones measure latency.
	rankedOutput = 100
	// Without the time of its first token a call says something about speed only when it is this long.
	boundOutput, boundMs = 1000, 1000

	// apiPrices says that a cost is what the tokens would cost at API prices, whatever the user pays.
	apiPrices = "apiPriceEquivalent"

	hourMs = 3_600_000
	dayMs  = 24 * hourMs
)

// What calls can be grouped by.
const (
	ByHour          = "hour"
	ByDay           = "day"
	ByAgent         = "agent"
	ByModel         = "model"
	ByProvider      = "provider"
	ByModelProvider = "modelProvider"
	ByPurpose       = "purpose"
	BySession       = "session"
	ByCwd           = "cwd"
	// ByAll makes one group of all calls, for figures that do not add up across groups.
	ByAll = "all"
)

// Labels can split a group further, and are what the figures of a day are kept apart by.
var Labels = []string{ByAgent, ByModel, ByProvider, ByModelProvider, ByPurpose}

// Grouping is how calls are grouped. A day is one of Calendar, or without it one at UTCOffset, in
// seconds east. The hours start at AnchorMs, or a number of whole hours from it.
type Grouping struct {
	By        string
	UTCOffset int
	AnchorMs  int64
	Calendar  *Calendar
}

// GroupKey names a group. A name a call does not have is "".
type GroupKey struct {
	Kind      string `json:"kind"`
	Date      string `json:"date,omitempty"`
	StartMs   int64  `json:"startMs,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
	SessionID string `json:"sessionID,omitempty"`
	Cwd       string `json:"cwd,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	// Category is what CategoryOf says about Cwd. The cache leaves it out.
	Category string `json:"category,omitempty"`
}

func (k GroupKey) compare(other GroupKey) int {
	return cmp.Or(cmp.Compare(k.Date, other.Date), cmp.Compare(k.StartMs, other.StartMs), cmp.Compare(k.Agent, other.Agent),
		cmp.Compare(k.Model, other.Model), cmp.Compare(k.Provider, other.Provider), cmp.Compare(k.SessionID, other.SessionID),
		cmp.Compare(k.Cwd, other.Cwd), cmp.Compare(k.Purpose, other.Purpose))
}

// at is the group of a time, by hour or day.
func (g Grouping) at(ms int64) GroupKey {
	switch {
	case g.By == ByHour:
		elapsed := ((ms%hourMs-g.AnchorMs%hourMs)%hourMs + hourMs) % hourMs
		return GroupKey{Kind: ByHour, StartMs: ms - elapsed}
	case g.Calendar != nil:
		_, _, date := g.Calendar.day(ms)
		return GroupKey{Kind: ByDay, Date: date}
	}
	return GroupKey{Kind: ByDay, Date: dateOf(ms, g.UTCOffset)}
}

func (g Grouping) of(entry *CallEntry) GroupKey {
	call := &entry.Call
	switch g.By {
	case ByHour, ByDay:
		return g.at(call.StartedAtMs)
	case BySession:
		return GroupKey{Kind: BySession, Agent: entry.Agent, SessionID: call.SessionID}
	case ByCwd:
		return GroupKey{Kind: ByCwd, Cwd: entry.CWD}
	}
	return labelsOf(entry).group(g.By)
}

func dateOf(ms int64, offset int) string {
	return time.UnixMilli(ms).In(time.FixedZone("", offset)).Format(time.DateOnly)
}

// labels are what a call can be selected and split by.
type labels struct {
	Agent     string `json:"agent"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	Failed    bool   `json:"failed,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

func labelsOf(entry *CallEntry) labels {
	call := &entry.Call
	return labels{entry.Agent, call.ModelName(), call.Provider, call.Purpose, call.ErrorCategory != "", call.Cancelled}
}

func (l labels) group(by string) GroupKey {
	key := GroupKey{Kind: by}
	switch by {
	case ByAgent:
		key.Agent = l.Agent
	case ByModel:
		key.Model = l.Model
	case ByProvider:
		key.Provider = l.Provider
	case ByModelProvider:
		key.Model, key.Provider = l.Model, l.Provider
	case ByPurpose:
		key.Purpose = l.Purpose
	}
	return key
}

func (l labels) compare(other labels) int {
	flags := func(l labels) int {
		sum := 0
		if l.Failed {
			sum += 2
		}
		if l.Cancelled {
			sum++
		}
		return sum
	}
	return cmp.Or(cmp.Compare(l.Agent, other.Agent), cmp.Compare(l.Model, other.Model), cmp.Compare(l.Provider, other.Provider),
		cmp.Compare(l.Purpose, other.Purpose), cmp.Compare(flags(l), flags(other)))
}

// CallSelector keeps calls by what a CallFilter cannot. "" among the names stands for calls without
// one, and an empty list keeps them all.
type CallSelector struct {
	Models, Providers, Purposes []string
	// Cwds are whole paths. Neither what is below them nor a longer name matches.
	Cwds []string
	// Failed keeps the failed calls, or the others.
	Failed *bool
	// Search has words that must all be in the names of a call, in any case.
	Search string
}

func (s CallSelector) keepsLabels(l labels) bool {
	listed := func(names []string, name string) bool { return len(names) == 0 || slices.Contains(names, name) }
	return listed(s.Models, l.Model) && listed(s.Providers, l.Provider) && listed(s.Purposes, l.Purpose) && (s.Failed == nil || *s.Failed == l.Failed)
}

// Matcher tells of each call whether the selector keeps it.
func (s CallSelector) Matcher() func(entry *CallEntry) bool {
	words := strings.Fields(strings.ToLower(s.Search))
	return func(entry *CallEntry) bool {
		if !s.keepsLabels(labelsOf(entry)) || len(s.Cwds) > 0 && !slices.Contains(s.Cwds, entry.CWD) {
			return false
		}
		if len(words) == 0 {
			return true
		}
		call := &entry.Call
		names := strings.ToLower(strings.Join([]string{call.Model, call.RequestedModel, call.Provider, call.Account, call.Purpose, entry.Agent, call.SessionID, entry.CWD}, "\x00"))
		return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(names, word) })
	}
}

// Totals are sums of the token counts calls report.
type Totals struct {
	Input        uint64 `json:"input,omitempty"`
	Output       uint64 `json:"output,omitempty"`
	CacheRead    uint64 `json:"cacheRead,omitempty"`
	CacheWrite5m uint64 `json:"cacheWrite5m,omitempty"`
	CacheWrite1h uint64 `json:"cacheWrite1h,omitempty"`
	Reasoning    uint64 `json:"reasoning,omitempty"`
}

func (t *Totals) add(other Totals) {
	t.Input += other.Input
	t.Output += other.Output
	t.CacheRead += other.CacheRead
	t.CacheWrite5m += other.CacheWrite5m
	t.CacheWrite1h += other.CacheWrite1h
	t.Reasoning += other.Reasoning
}

// Total is every token. Reasoning is part of the output.
func (t Totals) Total() uint64 {
	return t.Input + t.Output + t.CacheRead + t.CacheWrite5m + t.CacheWrite1h
}

// CostTotal is what the priced calls of a group would cost at API prices. The unpriced ones are not
// free, but have no price or no counts. NoTokenCalls is the subset of UnpricedCalls whose model had
// a price but whose call reported no token counts (for example, cancelled or failed before usage).
type CostTotal struct {
	USD              float64 `json:"usd"`
	Basis            string  `json:"basis"`
	PricedCalls      uint64  `json:"pricedCalls"`
	UnpricedCalls    uint64  `json:"unpricedCalls"`
	NoTokenCalls     uint64  `json:"noTokenCalls,omitempty"`
	ApproximateCalls uint64  `json:"approximateCalls"`
}

// MissingPriceCalls returns how many calls lacked a model price (excluding calls whose model had a
// price but that reported no token counts).
func (c *CostTotal) MissingPriceCalls() uint64 {
	if c == nil || c.UnpricedCalls <= c.NoTokenCalls {
		return 0
	}
	return c.UnpricedCalls - c.NoTokenCalls
}

// Speed is the output speed of a call. Kind is "measured" from the first token to the last, or
// "atLeast" over the whole call when the time of the first is not known.
type Speed struct {
	Kind            string  `json:"kind"`
	TokensPerSecond float64 `json:"tokensPerSecond"`
}

// SpeedOf is the speed of a call, and false when it did not finish or its times say nothing.
func SpeedOf(call *CallRecord) (Speed, bool) {
	output := count(call.Tokens.Output)
	if call.ErrorCategory != "" || call.Cancelled || output == 0 || call.DurationMs == nil {
		return Speed{}, false
	}
	speed := Speed{"measured", 0}
	duration := *call.DurationMs
	switch {
	case call.FirstTokenMs != nil && duration > *call.FirstTokenMs:
		duration -= *call.FirstTokenMs
	case output >= boundOutput && duration >= boundMs:
		speed.Kind = "atLeast"
	default:
		return Speed{}, false
	}
	speed.TokensPerSecond = float64(output) * 1000 / float64(duration)
	return speed, speed.TokensPerSecond <= maxSpeed
}

// Summary is the usage of a group of calls. Split is its second key when groups are split further.
type Summary struct {
	Key             GroupKey  `json:"key"`
	Split           *GroupKey `json:"split,omitempty"`
	Calls           uint64    `json:"calls"`
	FailedCalls     uint64    `json:"failedCalls"`
	CompactionCalls uint64    `json:"compactionCalls"`
	// CancelledCalls are not among the failed ones.
	CancelledCalls uint64 `json:"cancelledCalls"`
	ToolUses       uint64 `json:"toolUses"`
	Tokens         Totals `json:"tokens"`
	// CacheHitRate is cache reads over all input, over the calls that report cache counts.
	CacheHitRate *float64 `json:"cacheHitRate,omitempty"`
	// Cost is nil without a price table.
	Cost           *CostTotal `json:"cost,omitempty"`
	FirstStartedAt int64      `json:"firstStartedAtMs"`
	LastStartedAt  int64      `json:"lastStartedAtMs"`
	// Speed and FirstToken are only there when they were asked for and a call has them.
	Speed      *SpeedSummary      `json:"speed,omitempty"`
	FirstToken *FirstTokenSummary `json:"firstToken,omitempty"`
}

// SpeedSummary is the median output speed of Calls calls. LowerBound says that the speed of some is
// only known to be at least what it counts as.
type SpeedSummary struct {
	Calls                 uint64  `json:"calls"`
	MedianTokensPerSecond float64 `json:"medianTokensPerSecond"`
	LowerBound            bool    `json:"lowerBound,omitempty"`
}

// FirstTokenSummary is the average wait for the first token of Calls calls that finished.
type FirstTokenSummary struct {
	Calls     uint64  `json:"calls"`
	AverageMs float64 `json:"averageMs"`
}

// SpeedRank is the median output speed of a model.
type SpeedRank struct {
	Model string `json:"model"`
	SpeedSummary
}

// tally adds up calls. The cache keeps those of a day, with the speeds apart.
type tally struct {
	Calls      uint64  `json:"calls"`
	Failed     uint64  `json:"failed,omitempty"`
	Compaction uint64  `json:"compaction,omitempty"`
	Cancelled  uint64  `json:"cancelled,omitempty"`
	ToolUses   uint64  `json:"toolUses,omitempty"`
	Tokens     Totals  `json:"tokens"`
	CacheRead  uint64  `json:"cacheRead,omitempty"`
	CacheInput uint64  `json:"cacheInput,omitempty"`
	USD        float64 `json:"usd,omitempty"`
	Priced     uint64  `json:"priced,omitempty"`
	NoTokens   uint64  `json:"noTokens,omitempty"`
	Approx     uint64  `json:"approx,omitempty"`
	First      int64   `json:"first"`
	Last       int64   `json:"last"`
	FirstToken struct {
		Calls, Ms uint64
	} `json:"firstToken"`
	LowerBound bool      `json:"lowerBound,omitempty"`
	Speeds     []float64 `json:"-"`
}

func newTally() *tally { return &tally{First: math.MaxInt64, Last: math.MinInt64} }

func (t *tally) add(entry *CallEntry, prices *PriceTable) {
	call, tokens := &entry.Call, &entry.Call.Tokens
	t.Calls++
	if call.Compaction {
		t.Compaction++
	}
	switch {
	case call.ErrorCategory != "":
		t.Failed++
	case call.Cancelled:
		t.Cancelled++
	case call.FirstTokenMs != nil:
		t.FirstToken.Calls++
		t.FirstToken.Ms += *call.FirstTokenMs
	}
	t.ToolUses += count(call.ToolUses)
	t.First, t.Last = min(t.First, call.StartedAtMs), max(t.Last, call.StartedAtMs)
	totals := Totals{count(tokens.Input), count(tokens.Output), count(tokens.CacheRead), count(tokens.CacheWrite5m), count(tokens.CacheWrite1h), count(tokens.Reasoning)}
	t.Tokens.add(totals)
	if tokens.ReportsCache() {
		t.CacheRead += totals.CacheRead
		t.CacheInput += totals.Total() - totals.Output
	}
	if cost, ok := prices.CostOf(*entry); ok {
		t.USD += cost.USD
		t.Priced++
		if cost.Approximate {
			t.Approx++
		}
	} else if (tokens.Input == nil || tokens.Output == nil) && prices.HasPrice(*entry) {
		t.NoTokens++
	}
	if totals.Output >= rankedOutput {
		if speed, ok := SpeedOf(call); ok {
			t.Speeds = append(t.Speeds, speed.TokensPerSecond)
			t.LowerBound = t.LowerBound || speed.Kind == "atLeast"
		}
	}
}

func (t *tally) merge(other *tally) {
	t.Calls += other.Calls
	t.Failed += other.Failed
	t.Compaction += other.Compaction
	t.Cancelled += other.Cancelled
	t.ToolUses += other.ToolUses
	t.Tokens.add(other.Tokens)
	t.CacheRead += other.CacheRead
	t.CacheInput += other.CacheInput
	t.USD += other.USD
	t.Priced += other.Priced
	t.NoTokens += other.NoTokens
	t.Approx += other.Approx
	t.First, t.Last = min(t.First, other.First), max(t.Last, other.Last)
	t.FirstToken.Calls += other.FirstToken.Calls
	t.FirstToken.Ms += other.FirstToken.Ms
	t.LowerBound = t.LowerBound || other.LowerBound
	t.Speeds = append(t.Speeds, other.Speeds...)
}

func (t *tally) cost(prices *PriceTable) *CostTotal {
	if prices == nil {
		return nil
	}
	return &CostTotal{USD: t.USD, Basis: apiPrices, PricedCalls: t.Priced, UnpricedCalls: t.Calls - t.Priced, NoTokenCalls: t.NoTokens, ApproximateCalls: t.Approx}
}

func (t *tally) speed() *SpeedSummary {
	n := len(t.Speeds)
	if n == 0 {
		return nil
	}
	slices.Sort(t.Speeds)
	return &SpeedSummary{Calls: uint64(n), MedianTokensPerSecond: (t.Speeds[(n-1)/2] + t.Speeds[n/2]) / 2, LowerBound: t.LowerBound}
}

// group is the key of a group and the one it is split by.
type group struct{ key, split GroupKey }

type groups map[group]*tally

func (g groups) of(key, split GroupKey) *tally {
	sum := g[group{key, split}]
	if sum == nil {
		sum = newTally()
		g[group{key, split}] = sum
	}
	return sum
}

// summary shows a tally under a key. detail adds what only some views show.
func (t *tally) summary(key GroupKey, prices *PriceTable, detail bool) Summary {
	summary := Summary{Key: key, Calls: t.Calls, FailedCalls: t.Failed, CompactionCalls: t.Compaction, CancelledCalls: t.Cancelled,
		ToolUses: t.ToolUses, Tokens: t.Tokens, Cost: t.cost(prices), FirstStartedAt: t.First, LastStartedAt: t.Last}
	if t.CacheInput > 0 {
		rate := float64(t.CacheRead) / float64(t.CacheInput)
		summary.CacheHitRate = &rate
	}
	if detail {
		summary.Speed = t.speed()
		if t.FirstToken.Calls > 0 {
			summary.FirstToken = &FirstTokenSummary{t.FirstToken.Calls, float64(t.FirstToken.Ms) / float64(t.FirstToken.Calls)}
		}
	}
	return summary
}

// summaries are the groups in the order of their keys.
func (g groups) summaries(prices *PriceTable, detail bool) []Summary {
	summaries := make([]Summary, 0, len(g))
	for _, group := range slices.SortedFunc(maps.Keys(g), func(a, b group) int { return cmp.Or(a.key.compare(b.key), a.split.compare(b.split)) }) {
		summary := g[group].summary(group.key, prices, detail)
		if group.split.Kind != "" {
			summary.Split = &group.split
		}
		summaries = append(summaries, summary)
	}
	return summaries
}

// ranks are the models of groups by model, the fastest first.
func (g groups) ranks() []SpeedRank {
	ranks := []SpeedRank{}
	for group, t := range g {
		if speed := t.speed(); speed != nil && group.key.Model != "" {
			ranks = append(ranks, SpeedRank{group.key.Model, *speed})
		}
	}
	slices.SortFunc(ranks, func(a, b SpeedRank) int {
		return cmp.Or(cmp.Compare(b.MedianTokensPerSecond, a.MedianTokensPerSecond), cmp.Compare(a.Model, b.Model))
	})
	return ranks
}

// UsageQuery asks for the usage of the calls that Filter and Select keep.
type UsageQuery struct {
	Filter CallFilter
	Select CallSelector
	Prices *PriceTable
	Group  Grouping
	// Split is one of Labels, or "".
	Split string
	// Detail adds the speed and the first token of each group.
	Detail bool
	// Costliest is how many sessions to list in Usage.Sessions, which is nil without it.
	Costliest *int
}

// Usage is the usage of calls by group. Speeds ranks the models of the same calls.
type Usage struct {
	Summaries []Summary
	Speeds    []SpeedRank
	Sessions  *SessionFigures
}

// Usage reads the calls once for all of its figures.
func (s *Store) Usage(ctx context.Context, query UsageQuery) (Usage, error) {
	grouped, models, sessions := groups{}, groups{}, sessionTallies{}
	keeps := query.Select.Matcher()
	err := s.EachCall(ctx, query.Filter, func(entry CallEntry) error {
		if !keeps(&entry) {
			return nil
		}
		var split GroupKey
		if query.Split != "" {
			split = labelsOf(&entry).group(query.Split)
		}
		grouped.of(query.Group.of(&entry), split).add(&entry, query.Prices)
		models.of(labelsOf(&entry).group(ByModel), GroupKey{}).add(&entry, nil)
		if query.Costliest != nil {
			sessions.add(&entry, query.Prices)
		}
		return nil
	})
	if err != nil {
		return Usage{}, err
	}
	usage := Usage{Summaries: grouped.summaries(query.Prices, query.Detail), Speeds: models.ranks()}
	if query.Costliest != nil {
		figures := sessions.figures(query.Prices, *query.Costliest)
		usage.Sessions = &figures
	}
	return usage, nil
}

// ThreadUsage is the usage of the threads of a session besides its main one, by their IDs. It visits
// their calls by the time they started.
func (s *Store) ThreadUsage(ctx context.Context, filter CallFilter, prices *PriceTable, visit func(CallEntry)) (map[string]Summary, error) {
	threads := map[string]*tally{}
	err := s.EachCall(ctx, filter, func(entry CallEntry) error {
		if entry.Call.ThreadID == "" {
			return nil
		}
		of := threads[entry.Call.ThreadID]
		if of == nil {
			of = newTally()
			threads[entry.Call.ThreadID] = of
		}
		of.add(&entry, prices)
		visit(entry)
		return nil
	})
	usage := make(map[string]Summary, len(threads))
	for id, of := range threads {
		usage[id] = of.summary(GroupKey{}, prices, false)
	}
	return usage, err
}

// The orders of SortSummaries. Groups without a price come after the others, by their tokens.
const (
	OrderTokens         = "tokens"
	OrderUncachedTokens = "uncachedTokens"
	OrderCost           = "cost"
	OrderCostUncached   = "costUncached"
	OrderLastStarted    = "lastStartedAt"
)

// SortSummaries puts the largest first, and equal ones in the order of their keys. It is false for an
// order it does not know.
func SortSummaries(summaries []Summary, order string) bool {
	all := func(s Summary) uint64 { return s.Tokens.Total() }
	uncached := func(s Summary) uint64 { return s.Tokens.Input + s.Tokens.Output }
	cost := func(s Summary) float64 {
		if s.Cost == nil || s.Cost.PricedCalls == 0 {
			return -1
		}
		return s.Cost.USD
	}
	var compare func(a, b Summary) int
	switch order {
	case OrderTokens:
		compare = func(a, b Summary) int { return cmp.Compare(all(b), all(a)) }
	case OrderUncachedTokens:
		compare = func(a, b Summary) int { return cmp.Compare(uncached(b), uncached(a)) }
	case OrderCost:
		compare = func(a, b Summary) int { return cmp.Or(cmp.Compare(cost(b), cost(a)), cmp.Compare(all(b), all(a))) }
	case OrderCostUncached:
		compare = func(a, b Summary) int {
			return cmp.Or(cmp.Compare(cost(b), cost(a)), cmp.Compare(uncached(b), uncached(a)))
		}
	case OrderLastStarted:
		compare = func(a, b Summary) int { return cmp.Compare(b.LastStartedAt, a.LastStartedAt) }
	default:
		return false
	}
	// They come in the order of their keys.
	slices.SortStableFunc(summaries, compare)
	return true
}

// MessageCount is the messages of an hour or a day.
type MessageCount struct {
	Key      GroupKey `json:"key"`
	Messages uint64   `json:"messages"`
}

// Messages counts what EachMessageTime visits by hour or day, the oldest first.
func (s *Store) Messages(ctx context.Context, filter CallFilter, by Grouping) ([]MessageCount, error) {
	counts := map[GroupKey]uint64{}
	if err := s.EachMessageTime(ctx, filter, func(at int64) { counts[by.at(at)]++ }); err != nil {
		return nil, err
	}
	messages := make([]MessageCount, 0, len(counts))
	for _, key := range slices.SortedFunc(maps.Keys(counts), GroupKey.compare) {
		messages = append(messages, MessageCount{key, counts[key]})
	}
	return messages, nil
}
