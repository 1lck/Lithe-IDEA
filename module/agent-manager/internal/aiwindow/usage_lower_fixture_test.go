package aiwindow

import (
	"sort"
	"strconv"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// yearOfUsage gives the synthetic data a year of history behind the recent days: most days of the 53
// weeks before the last two have some requests, in sessions of a few folders, so the activity calendar
// has days to shade. It is deterministic, and the days it adds are older than every period the
// plainer set is summed over.
func yearOfUsage(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	cwds := []string{testHome + "/work/atlas", testHome + "/work/beacon", "/srv/shared/tools", testHome + "/work/harbor"}
	location := testNow.Location()
	known := map[string]int{}
	for i, session := range source.sessions {
		known[session.SessionID] = i
	}
	for back := 12; back <= 360; back++ {
		day := testNow.AddDate(0, 0, -back)
		weight := (back*7 + back/3) % 9
		if weekday := day.Weekday(); weekday == time.Saturday || weekday == time.Sunday {
			weight /= 2
		}
		if weight < 2 {
			continue
		}
		id := "y-" + strconv.Itoa(back/4)
		agent, agentID := alphaKey, "alpha"
		if (back/4)%3 == 0 {
			agent, agentID = betaKey, "beta"
		}
		cwd := cwds[(back/4)%len(cwds)]
		path := testHome + "/.records/" + agentID + "/" + id + ".jsonl"
		var last int64
		for n := 0; n < weight/2+1; n++ {
			at := time.Date(day.Year(), day.Month(), day.Day(), 10+n, 0, 0, 0, location).UnixMilli()
			last = max(last, at)
			input, output, cached := uint64(1500+weight*900+n*200), uint64(300+weight*120), uint64(9000+weight*1800)
			first, duration := uint64(700), uint64(6000+n*200)
			hit := float64(cached) / float64(cached+input)
			source.calls = append(source.calls, agents.CallRow{
				Agent: agent, PluginID: testPlugin, AgentID: agentID, Path: path, Cwd: cwd,
				Call: agents.CallRecord{
					Key: id + "-" + strconv.Itoa(back) + "-" + strconv.Itoa(n), SessionID: id, StartedAtMs: at,
					Model: "test-model-small", Effort: "medium", Provider: "test-provider",
					Tokens:       agents.CallTokens{Input: tokens(input), Output: tokens(output), CacheRead: tokens(cached)},
					FirstTokenMs: &first, DurationMs: &duration, RequestID: "req-" + id + "-" + strconv.Itoa(back) + "-" + strconv.Itoa(n),
				},
				Cost:         &agents.CallCost{USD: float64(input)*0.000003 + float64(output)*0.000015},
				CacheHitRate: &hit,
				Speed:        &agents.CallSpeed{Kind: "measured", TokensPerSecond: float64(output) / (float64(duration-first) / 1000)},
			})
		}
		if i, ok := known[id]; ok {
			source.sessions[i].UpdatedAtMs = max(source.sessions[i].UpdatedAtMs, last)
			continue
		}
		known[id] = len(source.sessions)
		source.sessions = append(source.sessions, agents.RecordedSession{
			Agent: agent, SessionID: id, Path: path, Cwd: cwd, StartedAtMs: last, UpdatedAtMs: last,
			PluginID: testPlugin, AgentID: agentID, Title: "Older work " + id, Model: "test-model-small",
		})
	}
	sort.SliceStable(source.calls, func(i, j int) bool { return source.calls[i].Call.StartedAtMs > source.calls[j].Call.StartedAtMs })
}

// manyAgentsLimits are the allowance of two agents with windows that differ in how much is used and
// when they reset, so a layout by window and each order of the cards have something to arrange.
func manyAgentsLimits() []agents.RateSnapshot {
	return []agents.RateSnapshot{
		{
			AtMs: ago(20 * time.Minute), Plan: "Team", PluginID: testPlugin, AgentID: "alpha",
			Windows: []agents.RateWindow{
				{ID: "primary", UsedPercent: 42, WindowMinutes: 300, ResetsAtMs: testNow.Add(3 * time.Hour).UnixMilli()},
				{ID: "secondary", UsedPercent: 18, WindowMinutes: 10080, ResetsAtMs: testNow.Add(4 * 24 * time.Hour).UnixMilli()},
			},
		},
		{
			AtMs: ago(35 * time.Minute), Plan: "Pro", PluginID: testPlugin, AgentID: "beta",
			Windows: []agents.RateWindow{
				{ID: "primary", UsedPercent: 91, WindowMinutes: 300, ResetsAtMs: testNow.Add(90 * time.Minute).UnixMilli()},
				{ID: "weekly", UsedPercent: 64, WindowMinutes: 10080, ResetsAtMs: testNow.Add(2 * 24 * time.Hour).UnixMilli()},
				{ID: "opus", Label: "Premium requests", UsedPercent: 7, WindowMinutes: 0},
			},
		},
	}
}
