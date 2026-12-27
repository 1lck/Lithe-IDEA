package records

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/coreapi"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/sessions"
)

const (
	maxFilterNames = 64
	maxCallsOffset = 50_000

	maxSubagents = 256
	// maxSubagentCalls is how many calls all subagents of an answer list. Their usage counts the others.
	maxSubagentCalls = 2000
)

var groupings = append([]string{sessions.ByHour, sessions.ByDay, sessions.BySession, sessions.ByCwd, sessions.ByAll}, sessions.Labels...)

func invalidQuery(details, message string) error {
	return agents.Refuse(coreapi.CodeInvalidRequest, "agentSessions."+details, message)
}

// selector checks the filters of calls a query has.
func selector(s sessions.CallSelector) (sessions.CallSelector, error) {
	tooLong := func(names []string, size int) bool {
		return len(names) > maxFilterNames || slices.ContainsFunc(names, func(name string) bool { return len(name) > size })
	}
	if tooLong(s.Models, maxLabel) || tooLong(s.Providers, maxLabel) || tooLong(s.Purposes, maxLabel) || tooLong(s.Cwds, maxDirectory) || len(s.Search) > maxLabel {
		return s, invalidQuery("invalidFilter", "Filter by at most 64 each of models, providers, purposes and directories; each name and the search text at most 256 bytes, each directory at most 4096.")
	}
	return s, nil
}

// grouping is how a query groups calls and messages.
func grouping(query agents.StatsQuery) (sessions.Grouping, error) {
	group := sessions.Grouping{By: query.GroupBy, UTCOffset: query.UTCOffsetSeconds, AnchorMs: query.HourAnchorMs}
	if group.AnchorMs == 0 {
		group.AnchorMs = -int64(group.UTCOffset) * 1000
	}
	byTime := group.By == sessions.ByHour || group.By == sessions.ByDay
	switch {
	case !slices.Contains(groupings, group.By) || max(group.UTCOffset, -group.UTCOffset) > maxUTCOffset || query.HourAnchorMs != 0 && group.By != sessions.ByHour:
		return group, invalidQuery("invalidGroup", "Group by hour, day, agent, model, provider, modelProvider, purpose, session, cwd or all. Only hour accepts hourAnchorMs.")
	case query.SplitBy != "" && !slices.Contains(sessions.Labels, query.SplitBy):
		return group, invalidQuery("invalidSplit", "Split by agent, model, provider, modelProvider or purpose.")
	case query.Messages && !byTime:
		return group, invalidQuery("invalidMessagesGroup", "Messages are counted by hour or day.")
	case query.Overview == nil:
		return group, nil
	case !byTime || query.SplitBy == "" || !query.Detail:
		return group, invalidQuery("invalidOverviewGroup", "An overview requires day or hour grouping, splitBy and detail.")
	}
	group.Calendar = &sessions.Calendar{TodayMs: query.Overview.TodayMs, InitialOffset: query.Overview.InitialOffset, Offsets: query.Overview.Offsets}
	if !group.Calendar.Valid() {
		return group, invalidQuery("invalidCalendar", "Supply valid offsets and chronologically ordered changes for the overview.")
	}
	return group, nil
}

// stats is the usage of the agents, with their latest rate limits.
func (r *Records) stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	answer := agents.Stats{Summaries: []agents.Summary{}, RateLimits: r.latestLimits()}
	if !validSessionIDs(query.SessionIDs) {
		return answer, invalidPayload("sessionIDs")
	}
	if query.Limit < 0 || query.Limit > sessions.MaxSessions || query.Offset < 0 {
		return answer, invalidQuery("invalidPage", "Ask for 1 to 500 summaries.")
	}
	group, err := grouping(query)
	if err != nil {
		return answer, err
	}
	selected, err := selector(sessions.CallSelector{
		Models: query.Models, Providers: query.Providers, Purposes: query.Purposes, Cwds: query.Cwds, Failed: query.Failed, Search: query.Search,
	})
	if err != nil {
		return answer, err
	}
	var costliest *int
	if query.Sessions != nil {
		answer.Sessions = &agents.SessionFigures{Costliest: []agents.SessionTotals{}}
		costliest = &query.Sessions.Top
	}
	keys := r.covered(query.Agents)
	if len(keys) == 0 {
		return answer, nil
	}
	at, err := r.at()
	if err != nil {
		return answer, err
	}
	filter := sessions.CallFilter{Agents: keys, SessionID: query.SessionID, SessionIDs: query.SessionIDs, SinceMs: optional(query.SinceMs), UntilMs: optional(query.UntilMs)}
	usage := sessions.UsageQuery{Filter: filter, Select: selected, Prices: r.prices.Load(), Group: group, Split: query.SplitBy, Detail: query.Detail, Costliest: costliest}
	if query.Overview != nil {
		overview, err := at.store.Overview(ctx, sessions.OverviewQuery{
			Filter: filter, Select: selected, Prices: usage.Prices, Group: group, Split: query.SplitBy, Calendar: group.Calendar,
		})
		if err != nil {
			return answer, err
		}
		r.reportFailure("agent_usage_cache", overview.CacheError)
		answer.Summaries, answer.Groups, answer.Series = overview.Totals, overview.Groups, overview.Series
		if query.Overview.Speeds {
			answer.Speeds = overview.Speeds
		}
	}
	if query.Overview == nil || costliest != nil {
		read, err := at.store.Usage(ctx, usage)
		if err != nil {
			return answer, err
		}
		answer.Sessions = read.Sessions
		if query.Overview == nil {
			answer.Summaries, answer.Speeds = read.Summaries, read.Speeds
		}
	}
	if query.Overview == nil {
		if query.OrderBy != "" && !sessions.SortSummaries(answer.Summaries, query.OrderBy) {
			return answer, invalidPayload("orderBy")
		}
		if query.OrderBy != "" || query.Offset != 0 || query.Limit != 0 {
			answer.TotalSummaries = len(answer.Summaries)
			start := min(query.Offset, len(answer.Summaries))
			answer.Summaries = answer.Summaries[start:min(start+cmp.Or(query.Limit, math.MaxInt32), len(answer.Summaries))]
		}
	}
	if group.By == sessions.ByCwd {
		for i := range answer.Summaries {
			key := &answer.Summaries[i].Key
			key.Category = string(sessions.CategoryOf(key.Cwd, at.Home))
		}
	}
	if query.Messages {
		answer.Messages, err = at.store.Messages(ctx, filter, group)
	}
	return answer, err
}

// calls is a page of the calls, the last first.
func (r *Records) calls(ctx context.Context, query agents.CallsQuery) (agents.CallList, error) {
	answer := agents.CallList{Calls: []agents.CallRow{}}
	if query.Limit < 1 || query.Limit > agents.MaxCallsPage || query.Offset < 0 || query.Offset > maxCallsOffset {
		return answer, invalidQuery("invalidPage", "Ask for 1 to 500 calls at an offset of at most 50000.")
	}
	models := query.Models
	if query.Model != "" {
		if len(models) != 0 && !slices.Contains(models, query.Model) {
			return answer, nil
		}
		models = []string{query.Model}
	}
	selected, err := selector(sessions.CallSelector{
		Models: models, Providers: query.Providers, Purposes: query.Purposes, Cwds: query.Cwds, Failed: query.Failed, Search: query.Search,
	})
	if err != nil {
		return answer, err
	}
	keys := r.covered(query.Agents)
	if len(keys) == 0 {
		return answer, nil
	}
	at, err := r.at()
	if err != nil {
		return answer, err
	}
	// The calls come the oldest first, so only the last ones seen can be on the page.
	keeps, kept := selected.Matcher(), query.Offset+query.Limit
	var last []sessions.CallEntry
	err = at.store.EachCall(ctx, sessions.CallFilter{
		Agents: keys, SessionID: query.SessionID, SinceMs: optional(query.SinceMs), UntilMs: optional(query.UntilMs),
	}, func(entry sessions.CallEntry) error {
		if keeps(&entry) {
			if len(last) < kept {
				last = append(last, entry)
			} else {
				last[answer.Total%uint64(kept)] = entry
			}
			answer.Total++
		}
		return nil
	})
	if err != nil {
		return answer, err
	}
	// The one before the next to be replaced is the last call.
	page := make([]sessions.CallEntry, 0, query.Limit)
	for back := query.Offset; back < len(last); back++ {
		page = append(page, last[(answer.Total-1-uint64(back))%uint64(kept)])
	}
	prices := r.prices.Load()
	for _, entry := range page {
		answer.Calls = append(answer.Calls, r.callRow(entry, prices))
	}
	if query.Previews {
		err = r.addPreviews(ctx, at, page, answer.Calls)
	}
	return answer, err
}

func (r *Records) callRow(entry sessions.CallEntry, prices *sessions.PriceTable) agents.CallRow {
	plugin, agent, _ := splitKey(entry.Agent)
	call := &entry.Call
	row := agents.CallRow{
		Agent: entry.Agent, PluginID: plugin, AgentID: agent, Path: entry.Path, Cwd: entry.CWD, Call: *call, ReadBytes: entry.ReadBytes, Generation: entry.Generation,
	}
	if cost, ok := prices.CostOf(entry); ok {
		row.Cost = &cost
	}
	if speed, ok := sessions.SpeedOf(call); ok {
		row.Speed = &speed
	}
	written, _ := call.Tokens.CacheWrite()
	prompt := value(call.Tokens.Input) + value(call.Tokens.CacheRead) + written
	if call.Tokens.ReportsCache() && prompt > 0 {
		rate := float64(value(call.Tokens.CacheRead)) / float64(prompt)
		row.CacheHitRate = &rate
	}
	if call.Tokens.Input != nil {
		row.Context = &agents.CallContext{Tokens: prompt}
		if window := r.windows.of(entry.Agent, call.ModelName()); window != 0 {
			share := float64(prompt) / float64(window)
			row.Context.Window, row.Context.Share = &window, &share
		}
	}
	return row
}

// addPreviews adds the start of what the user wrote for each call. The calls of a turn share it, and
// it is read once.
func (r *Records) addPreviews(ctx context.Context, at *place, entries []sessions.CallEntry, rows []agents.CallRow) error {
	var prompts []excerpt
	places := map[excerpt]int{}
	for _, entry := range entries {
		if entry.Call.PromptRange != nil {
			prompt := excerpt{entry.Agent, entry.Path, *entry.Call.PromptRange}
			if _, ok := places[prompt]; !ok {
				places[prompt] = len(prompts)
				prompts = append(prompts, prompt)
			}
		}
	}
	messages, err := r.excerptMessages(ctx, at, prompts)
	for i, entry := range entries {
		if entry.Call.PromptRange != nil {
			prompt := places[excerpt{entry.Agent, entry.Path, *entry.Call.PromptRange}]
			rows[i].PromptPreview = sessions.PreviewOf(textsOf(messages[prompt], "user"))
		}
	}
	return err
}

// subagents are the threads of a session besides its main one, the first started first. The files
// describe some, and calls name the others.
func (r *Records) subagents(ctx context.Context, request sessionRequest) (agents.Subagents, error) {
	answer := agents.Subagents{Subagents: []agents.Subagent{}}
	known, err := r.readable(request.Agent)
	if err != nil {
		return answer, err
	}
	at, err := r.at()
	if err != nil {
		return answer, err
	}
	session, err := at.session(ctx, request.Agent, request.SessionID)
	if err != nil {
		return answer, err
	}
	threads, err := at.store.Threads(ctx, request.Agent, session.SessionID)
	if err != nil {
		return answer, err
	}
	type subagent struct {
		agents.Subagent
		title *excerpt
		begun int64
	}
	found := map[string]*subagent{}
	for _, thread := range threads {
		described := &subagent{begun: math.MaxInt64, Subagent: agents.Subagent{
			ThreadID: thread.ThreadID, ParentThreadID: thread.ParentThreadID, Kind: thread.Kind, StartedAtMs: value(thread.StartedAtMs), UpdatedAtMs: value(thread.UpdatedAtMs),
		}}
		if thread.StartedAtMs != nil {
			described.begun = *thread.StartedAtMs
		}
		if thread.TitleRange != nil {
			described.title = &excerpt{request.Agent, thread.TitlePath, *thread.TitleRange}
		}
		found[thread.ThreadID] = described
	}
	prices, rows := r.prices.Load(), 0
	usage, err := at.store.ThreadUsage(ctx, sessions.CallFilter{Agents: []string{request.Agent}, SessionID: session.SessionID}, prices, func(entry sessions.CallEntry) {
		of := found[entry.Call.ThreadID]
		if of == nil {
			of = &subagent{begun: math.MaxInt64, Subagent: agents.Subagent{ThreadID: entry.Call.ThreadID}}
			found[entry.Call.ThreadID] = of
		}
		of.begun = min(of.begun, cmp.Or(of.StartedAtMs, entry.Call.StartedAtMs))
		if rows++; rows <= maxSubagentCalls {
			of.Calls = append(of.Calls, r.callRow(entry, prices))
		} else {
			of.CallsTruncated = true
		}
	})
	if err != nil {
		return answer, err
	}
	var ordered []*subagent
	for id, of := range found {
		if summary, ok := usage[id]; ok {
			of.Usage = &summary
		}
		if of.Calls == nil {
			of.Calls = []agents.CallRow{}
		}
		ordered = append(ordered, of)
	}
	slices.SortFunc(ordered, func(a, b *subagent) int {
		return cmp.Or(cmp.Compare(a.begun, b.begun), cmp.Compare(a.ThreadID, b.ThreadID))
	})
	if len(ordered) > maxSubagents {
		ordered, answer.Truncated = ordered[:maxSubagents], true
	}
	var titled []*subagent
	var titles []excerpt
	for _, of := range ordered {
		if of.title != nil {
			titled, titles = append(titled, of), append(titles, *of.title)
		}
	}
	err = r.readExcerpts(ctx, at, titles, titleBudget, func(_ *agent, from *rooted, batch []int, items []readItem) error {
		read, err := r.titlesOf(ctx, known, from, items)
		for i, title := range read {
			titled[batch[i]].Title = title
		}
		return err
	})
	for _, of := range ordered {
		answer.Subagents = append(answer.Subagents, of.Subagent)
	}
	return answer, err
}
