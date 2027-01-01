package aiwindow

import (
	"maps"
	"os"
	"path/filepath"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

const (
	// usageSnapshotFile persists the Usage page's last aggregated views and their read watermarks
	// so reopening shows data immediately and only queries unmarked calls after the watermark.
	usageSnapshotFile          = "ai-usage-snapshot.json"
	usageSnapshotSchemaVersion = 1

	opSnapshotLoad = "ai_usage_snapshot_load"
	opSnapshotSave = "ai_usage_snapshot_save"
)

type usageSnapshot struct {
	Version  int                              `json:"version"`
	SavedAt  time.Time                        `json:"savedAt"`
	Overview map[string]usageOverviewSnapshot `json:"overview,omitempty"`
	Requests map[string]usageRequestsSnapshot `json:"requests,omitempty"`
}

type usageSlotSnapshot struct {
	X      float32                   `json:"x"`
	Week   bool                      `json:"week,omitempty"`
	From   int64                     `json:"from"`
	Until  int64                     `json:"until"`
	Groups map[string]agents.Summary `json:"groups,omitempty"`
}

type usageOverviewSnapshot struct {
	At                time.Time                `json:"at"`
	Since             int64                    `json:"since"`
	Until             int64                    `json:"until,omitempty"`
	CoveredUntilMs    int64                    `json:"coveredUntilMs"`
	Hourly            bool                     `json:"hourly,omitempty"`
	Split             string                   `json:"split,omitempty"`
	Total             agents.Summary           `json:"total"`
	Groups            []agents.Summary         `json:"groups,omitempty"`
	Slots             []usageSlotSnapshot      `json:"slots,omitempty"`
	Limits            []agents.RateSnapshot    `json:"limits,omitempty"`
	Speeds            []agents.SpeedRank       `json:"speeds,omitempty"`
	SpeedsOK          bool                     `json:"speedsOK,omitempty"`
	Projects          []agents.Summary         `json:"projects,omitempty"`
	ProjectsTotal     int                      `json:"projectsTotal,omitempty"`
	SessionRanks      []agents.Summary         `json:"sessionRanks,omitempty"`
	SessionRanksTotal int                      `json:"sessionRanksTotal,omitempty"`
	Titles            []agents.RecordedSession `json:"titles,omitempty"`
	RanksOK           bool                     `json:"ranksOK,omitempty"`
	Messages          uint64                   `json:"messages,omitempty"`
	MessagesOK        bool                     `json:"messagesOK,omitempty"`
	PerSession        *agents.SessionFigures   `json:"perSession,omitempty"`
}

type usageRequestsSnapshot struct {
	At             time.Time           `json:"at"`
	Since          int64               `json:"since"`
	Until          int64               `json:"until,omitempty"`
	CoveredUntilMs int64               `json:"coveredUntilMs"`
	List           agents.CallList     `json:"list"`
	TotalSummary   agents.Summary      `json:"totalSummary"`
	Slots          []usageSlotSnapshot `json:"slots,omitempty"`
	Hourly         bool                `json:"hourly,omitempty"`
}

var usageSplitNames = map[usageSplit]string{
	splitModel:         "model",
	splitModelProvider: "modelProvider",
	splitProvider:      "provider",
	splitAgent:         "agent",
	splitPurpose:       "purpose",
}

// statsWatermark returns the latest call start timestamp covered by answer.
func statsWatermark(answer agents.Stats) int64 {
	var maxMs int64
	for _, s := range answer.Summaries {
		maxMs = max(maxMs, s.LastStartedAt)
	}
	for _, s := range answer.Groups {
		maxMs = max(maxMs, s.LastStartedAt)
	}
	for _, s := range answer.Series {
		maxMs = max(maxMs, s.LastStartedAt)
	}
	return maxMs
}

// callsWatermark returns the latest call start timestamp covered by a Calls + Stats response pair.
func callsWatermark(list agents.CallList, stats agents.Stats) int64 {
	maxMs := statsWatermark(stats)
	for _, row := range list.Calls {
		maxMs = max(maxMs, row.Call.StartedAtMs)
	}
	return maxMs
}

func snapshotSlots(slots []slot) []usageSlotSnapshot {
	if len(slots) == 0 {
		return nil
	}
	out := make([]usageSlotSnapshot, len(slots))
	for i, s := range slots {
		out[i] = usageSlotSnapshot{
			X:      s.x,
			Week:   s.week,
			From:   s.from,
			Until:  s.until,
			Groups: maps.Clone(s.groups),
		}
	}
	return out
}

func restoreSlots(snaps []usageSlotSnapshot) []slot {
	if len(snaps) == 0 {
		return nil
	}
	out := make([]slot, len(snaps))
	for i, s := range snaps {
		groups := maps.Clone(s.Groups)
		if groups == nil {
			groups = map[string]agents.Summary{}
		}
		out[i] = slot{
			x:      s.X,
			week:   s.Week,
			from:   s.From,
			until:  s.Until,
			groups: groups,
		}
	}
	return out
}

func (c *usageCache) buildSnapshot(now time.Time) (usageSnapshot, bool) {
	snap := usageSnapshot{
		Version: usageSnapshotSchemaVersion,
		SavedAt: now,
	}
	c.overview.mu.Lock()
	for p := range c.overview.entries {
		period := usagePeriod(p)
		name := usagePeriodNames[period]
		entry := c.overview.entries[p]
		if !entry.ok || name == "" || !sameDay(entry.at, now) {
			continue
		}
		o := entry.content
		groups := make([]agents.Summary, len(o.groups))
		for i, g := range o.groups {
			groups[i] = g.summary
		}
		var titles []agents.RecordedSession
		if len(o.titles) > 0 {
			titles = make([]agents.RecordedSession, 0, len(o.titles))
			for _, s := range o.titles {
				titles = append(titles, s)
			}
		}
		var perSession *agents.SessionFigures
		if o.perSession != nil {
			cp := *o.perSession
			perSession = &cp
		}
		if snap.Overview == nil {
			snap.Overview = make(map[string]usageOverviewSnapshot)
		}
		snap.Overview[name] = usageOverviewSnapshot{
			At:                entry.at,
			Since:             o.since,
			Until:             o.until,
			CoveredUntilMs:    o.coveredUntilMs,
			Hourly:            o.hourly,
			Split:             usageSplitNames[o.split],
			Total:             o.total,
			Groups:            groups,
			Slots:             snapshotSlots(o.slots),
			Limits:            append([]agents.RateSnapshot(nil), o.limits...),
			Speeds:            append([]agents.SpeedRank(nil), o.speeds...),
			SpeedsOK:          o.speedsOK,
			Projects:          append([]agents.Summary(nil), o.projects...),
			ProjectsTotal:     o.projectsTotal,
			SessionRanks:      append([]agents.Summary(nil), o.sessionRanks...),
			SessionRanksTotal: o.sessionRanksTotal,
			Titles:            titles,
			RanksOK:           o.ranksOK,
			Messages:          o.messages,
			MessagesOK:        o.messagesOK,
			PerSession:        perSession,
		}
	}
	c.overview.mu.Unlock()

	c.requests.mu.Lock()
	for p := range c.requests.entries {
		period := usagePeriod(p)
		name := usagePeriodNames[period]
		entry := c.requests.entries[p]
		if !entry.ok || name == "" || !sameDay(entry.at, now) {
			continue
		}
		r := entry.content
		// Strip conversation prompt previews before writing to disk so the snapshot never stores
		// conversation text.
		calls := make([]agents.CallRow, len(r.list.Calls))
		copy(calls, r.list.Calls)
		for i := range calls {
			calls[i].PromptPreview = ""
		}
		list := r.list
		list.Calls = calls
		if snap.Requests == nil {
			snap.Requests = make(map[string]usageRequestsSnapshot)
		}
		snap.Requests[name] = usageRequestsSnapshot{
			At:             entry.at,
			Since:          r.since,
			Until:          r.until,
			CoveredUntilMs: r.coveredUntilMs,
			List:           list,
			TotalSummary:   r.totalSummary,
			Slots:          snapshotSlots(r.slots),
			Hourly:         r.hourly,
		}
	}
	c.requests.mu.Unlock()

	return snap, len(snap.Overview) > 0 || len(snap.Requests) > 0
}

// saveUsageSnapshotAsync snapshots the current marked usage cache in memory and persists it on a
// background goroutine so closing the window is never blocked by disk I/O.
func (m *Model) saveUsageSnapshotAsync() {
	st := m.opts.Store
	if st == nil {
		return
	}
	c := m.cache
	seq := c.snapshotSeq.Load()
	snap, ok := c.buildSnapshot(m.now())
	if !ok || !c.snapshotSeq.CompareAndSwap(seq, seq+1) {
		return
	}
	failed := m.opts.Failed
	go func() {
		c.snapshotMu.Lock()
		defer c.snapshotMu.Unlock()
		if c.snapshotSeq.Load() != seq+1 {
			return
		}
		if err := st.Save(usageSnapshotFile, snap); err != nil && failed != nil {
			failed(opSnapshotSave, errorCode(err))
		}
	}()
}

// clearUsageSnapshotAsync removes any persisted snapshot when records are forgotten or prices change.
func (m *Model) clearUsageSnapshotAsync() {
	m.cache.clearSnapshotAsync(m.opts)
}

// clearSnapshotAsync also handles imports completed without an open AI window.
func (c *usageCache) clearSnapshotAsync(opts WindowOptions) {
	c.invalidated.Store(true)
	seq := c.snapshotSeq.Add(1)
	st := opts.Store
	if st == nil {
		return
	}
	path := filepath.Join(st.Dir(), usageSnapshotFile)
	go func() {
		c.snapshotMu.Lock()
		defer c.snapshotMu.Unlock()
		if c.snapshotSeq.Load() != seq {
			return
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) && opts.Failed != nil {
			opts.Failed(opSnapshotSave, errorCode(err))
		}
	}()
}

// restoreUsageSnapshot populates empty in-memory period caches from the last persisted snapshot
// when it matches the current schema and local calendar day.
func (m *Model) restoreUsageSnapshot() {
	st := m.opts.Store
	if st == nil || m.cache.invalidated.Load() {
		return
	}
	var snap usageSnapshot
	found, err := st.Load(usageSnapshotFile, &snap)
	if err != nil {
		m.failed(opSnapshotLoad, err)
		return
	}
	if !found || snap.Version != usageSnapshotSchemaVersion {
		return
	}
	now := m.now()
	if !sameDay(snap.SavedAt, now) {
		return
	}
	for name, entry := range snap.Overview {
		period, ok := named(usagePeriodNames, name)
		if !ok || !period.cached() || !sameDay(entry.At, now) {
			continue
		}
		if _, exists := m.cache.overview.get(period, now); exists {
			continue
		}
		split := splitModel
		if s, ok := named(usageSplitNames, entry.Split); ok {
			split = s
		}
		o := overviewContent{
			since:             entry.Since,
			until:             entry.Until,
			coveredUntilMs:    entry.CoveredUntilMs,
			fromSnapshot:      true,
			hourly:            entry.Hourly,
			split:             split,
			total:             entry.Total,
			groups:            rankGroups(entry.Groups, m.usage.excludeCache),
			slots:             restoreSlots(entry.Slots),
			limits:            entry.Limits,
			speeds:            entry.Speeds,
			speedsOK:          entry.SpeedsOK,
			projects:          entry.Projects,
			projectsTotal:     entry.ProjectsTotal,
			sessionRanks:      entry.SessionRanks,
			sessionRanksTotal: entry.SessionRanksTotal,
			ranksOK:           entry.RanksOK,
			messages:          entry.Messages,
			messagesOK:        entry.MessagesOK,
			perSession:        entry.PerSession,
		}
		if len(entry.Titles) > 0 {
			o.titles = make(map[sessionRef]agents.RecordedSession, len(entry.Titles))
			for _, s := range entry.Titles {
				o.titles[sessionRef{s.Agent, s.SessionID}] = s
			}
		}
		o.recomputeTotals()
		m.cache.overview.put(period, entry.At, o)
	}
	for name, entry := range snap.Requests {
		period, ok := named(usagePeriodNames, name)
		if !ok || !period.cached() || !sameDay(entry.At, now) {
			continue
		}
		if _, exists := m.cache.requests.get(period, now); exists {
			continue
		}
		r := requestsContent{
			since:          entry.Since,
			until:          entry.Until,
			coveredUntilMs: entry.CoveredUntilMs,
			fromSnapshot:   true,
			list:           entry.List,
			totalSummary:   entry.TotalSummary,
			slots:          restoreSlots(entry.Slots),
			hourly:         entry.Hourly,
		}
		r.recomputeFromSummary()
		m.cache.requests.put(period, entry.At, r)
	}
}

// recomputeTotals refreshes derived card counters from o.total.
func (o *overviewContent) recomputeTotals() {
	total := o.total
	o.totals = sums(total.Tokens)
	o.calls, o.failed, o.compactions = total.Calls, total.FailedCalls, total.CompactionCalls
	o.cost, o.priced, o.unpriced = 0, false, 0
	if total.Cost != nil {
		o.unpriced = total.Cost.MissingPriceCalls()
		if total.Cost.PricedCalls > 0 {
			o.cost, o.priced = total.Cost.USD, true
		}
	}
}

func (r *requestsContent) recomputeFromSummary() {
	total := r.totalSummary
	r.totals = sums(total.Tokens)
	r.calls, r.failed = total.Calls, total.FailedCalls
	r.cost, r.priced, r.unpriced = 0, false, 0
	if total.Cost != nil {
		r.unpriced = total.Cost.MissingPriceCalls()
		if total.Cost.PricedCalls > 0 {
			r.cost, r.priced = total.Cost.USD, true
		}
	}
	r.hit = total.CacheHitRate
}

// mergeSummaryHitRate recomputes CacheHitRate from combined token counts when both sides report
// cache counts or one side reports a rate.
func mergeSummaryHitRate(dst *agents.Summary, delta agents.Summary) {
	sent := dst.Tokens.Input + dst.Tokens.CacheRead + dst.Tokens.CacheWrite5m + dst.Tokens.CacheWrite1h
	if sent > 0 && (dst.CacheHitRate != nil || delta.CacheHitRate != nil) {
		rate := float64(dst.Tokens.CacheRead) / float64(sent)
		dst.CacheHitRate = &rate
	}
}

// mergeOverviewDelta folds unmarked calls returned for SinceMs = base.coveredUntilMs + 1 into base.
func mergeOverviewDelta(base overviewContent, delta agents.Stats, from, until int64, hourly bool, split usageSplit, now time.Time, offset int, excludeCache bool) (overviewContent, bool) {
	if len(delta.Summaries) == 0 && len(delta.Groups) == 0 && len(delta.Series) == 0 {
		out := base
		out.fromSnapshot = false
		if len(delta.RateLimits) > 0 {
			out.limits = delta.RateLimits
		}
		return out, false
	}

	out := base
	out.fromSnapshot = false
	out.total = base.total
	if len(delta.Summaries) > 0 {
		addSummary(&out.total, delta.Summaries[0])
		mergeSummaryHitRate(&out.total, delta.Summaries[0])
	}
	out.recomputeTotals()

	// Merge groups by stable group ID.
	groupMap := make(map[string]agents.Summary, len(base.groups)+len(delta.Groups))
	for _, g := range base.groups {
		groupMap[g.id] = g.summary
	}
	for _, s := range delta.Groups {
		id := groupID(s.Key)
		if existing, ok := groupMap[id]; ok {
			addSummary(&existing, s)
			mergeSummaryHitRate(&existing, s)
			groupMap[id] = existing
		} else {
			groupMap[id] = s
		}
	}
	mergedGroups := make([]agents.Summary, 0, len(groupMap))
	for _, s := range groupMap {
		mergedGroups = append(mergedGroups, s)
	}
	out.groups = rankGroups(mergedGroups, excludeCache)

	// Merge chart slots by bucket start time.
	deltaSlots := layoutSlots(delta.Series, hourly, from, until, now, offset)
	out.slots = mergeSlots(base.slots, deltaSlots)

	if len(delta.RateLimits) > 0 {
		out.limits = delta.RateLimits
	}
	if len(delta.Speeds) > 0 {
		out.speeds, out.speedsOK = delta.Speeds, true
	}
	if len(delta.Messages) > 0 {
		out.messages += sumMessages(delta.Messages)
		out.messagesOK = true
	}
	out.coveredUntilMs = max(base.coveredUntilMs, statsWatermark(delta))
	return out, true
}

func mergeSlots(base, delta []slot) []slot {
	if len(base) == 0 {
		return delta
	}
	out := make([]slot, len(base))
	byFrom := make(map[int64]int, len(base))
	for i, s := range base {
		out[i] = slot{x: s.x, week: s.week, from: s.from, until: s.until, groups: maps.Clone(s.groups)}
		if out[i].groups == nil {
			out[i].groups = map[string]agents.Summary{}
		}
		byFrom[s.from] = i
	}
	for _, ds := range delta {
		if len(ds.groups) == 0 {
			continue
		}
		if idx, ok := byFrom[ds.from]; ok {
			for id, s := range ds.groups {
				if existing, found := out[idx].groups[id]; found {
					addSummary(&existing, s)
					mergeSummaryHitRate(&existing, s)
					out[idx].groups[id] = existing
				} else {
					out[idx].groups[id] = s
				}
			}
		} else {
			cp := slot{x: ds.x, week: ds.week, from: ds.from, until: ds.until, groups: maps.Clone(ds.groups)}
			byFrom[cp.from] = len(out)
			out = append(out, cp)
		}
	}
	return out
}

// mergeRequestsDelta prepends unmarked calls returned for SinceMs = base.coveredUntilMs + 1 into base.
func mergeRequestsDelta(base requestsContent, deltaCalls agents.CallList, deltaStats agents.Stats, from, until int64, hourly bool, split usageSplit, now time.Time, offset int, excludeCache bool) (requestsContent, bool) {
	if len(deltaCalls.Calls) == 0 && len(deltaStats.Summaries) == 0 {
		out := base
		out.fromSnapshot = false
		return out, false
	}
	out := base
	out.fromSnapshot = false
	seen := make(map[string]struct{}, len(base.list.Calls)+len(deltaCalls.Calls))
	merged := make([]agents.CallRow, 0, min(requestsPage, len(deltaCalls.Calls)+len(base.list.Calls)))
	keyOf := func(row agents.CallRow) string {
		return row.Agent + "\x00" + row.Call.SessionID + "\x00" + row.Call.Key
	}
	added := 0
	for _, row := range deltaCalls.Calls {
		k := keyOf(row)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		merged = append(merged, row)
		added++
		if len(merged) >= requestsPage {
			break
		}
	}
	for _, row := range base.list.Calls {
		if len(merged) >= requestsPage {
			break
		}
		k := keyOf(row)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		merged = append(merged, row)
	}
	out.list.Calls = merged
	out.list.Total = max(base.list.Total+uint64(added), uint64(len(merged)))

	if len(deltaStats.Summaries) > 0 {
		addSummary(&out.totalSummary, deltaStats.Summaries[0])
		mergeSummaryHitRate(&out.totalSummary, deltaStats.Summaries[0])
		out.recomputeFromSummary()
	}
	if len(deltaStats.Series) > 0 {
		deltaSlots := layoutSlots(deltaStats.Series, hourly, from, until, now, offset)
		out.slots = mergeSlots(base.slots, deltaSlots)
	}
	out.coveredUntilMs = max(base.coveredUntilMs, callsWatermark(deltaCalls, deltaStats))
	return out, true
}
