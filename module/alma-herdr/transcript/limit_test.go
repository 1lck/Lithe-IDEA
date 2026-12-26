package transcript

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func TestUsageLimitOfATranscript(t *testing.T) {
	const (
		user      = `{"type":"user","message":{"role":"user","content":"run tests"}}`
		hit       = `{"type":"assistant","timestamp":"2026-10-17T05:00:00.000Z","isApiErrorMessage":true,"apiError":"usage_limit_reached","error":"rate_limit","apiErrorStatus":429,"quotaLimits":{"status":"rejected","resetsAt":1792305600,"rateLimitType":"five_hour"},"message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"You've hit your session limit · resets 2:40pm (Asia/Singapore)"}]}}`
		piUser    = `{"type":"message","message":{"role":"user","content":"hello"}}`
		piHit     = `{"type":"message","timestamp":"2026-12-15T01:00:00Z","message":{"role":"assistant","stopReason":"error","errorMessage":"429 Rate limit exceeded, try again in 15 minutes"}}`
		started   = `{"type":"event_msg","payload":{"type":"task_started"}}`
		completed = `{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":null}}`
		aborted   = `{"type":"event_msg","payload":{"type":"turn_aborted","reason":"error"}}`
		replied   = `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done."}]}}`
	)
	counts := func(limits string) string {
		return `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{` + limits + `}}}`
	}
	full := `"primary":{"used_percent":100,"resets_at":1797907322}`
	week := time.Unix(1797907322, 0)
	credits := func(balance string) string {
		return full + `,"credits":{"has_credits":true,"unlimited":false,"balance":"` + balance + `"}`
	}
	for _, c := range []struct {
		name   string
		agent  core.AgentKind
		lines  []string
		found  bool
		at     time.Time
		window string
	}{
		{"claude", core.AgentClaude, []string{user, hit}, true, time.Unix(1792305600, 0), core.WindowFiveHours},
		{"claude, with entries of its own after it", core.AgentClaude, []string{user, hit, `{"type":"system"}`, `{"type":"user","isMeta":true}`}, true, time.Unix(1792305600, 0), core.WindowFiveHours},
		{"claude, gone on since", core.AgentClaude, []string{hit, user}, false, time.Time{}, ""},
		{"claude, without a time", core.AgentClaude, []string{user, `{"type":"assistant","isApiErrorMessage":true,"apiErrorStatus":429,"message":{"content":[{"type":"text","text":"Request rejected (429) · Upstream rate limit exceeded"}]}}`}, true, time.Time{}, ""},
		{"claude, of two windows the last", core.AgentClaude, []string{user, `{"type":"assistant","isApiErrorMessage":true,"apiError":"usage_limit_reached","quotaLimits":{"fiveHour":{"status":"rejected","resetsAt":1797800000,"rateLimitType":"five_hour"},"sevenDay":{"status":"rejected","resetsAt":1797907322,"rateLimitType":"seven_day"},"monthly":{"status":"allowed","resetsAt":1799907322}},"message":{"model":"<synthetic>","content":[{"type":"text","text":"You've hit your usage limit"}]}}`}, true, week, core.WindowWeekly},
		{"claude, another error", core.AgentClaude, []string{user, `{"type":"assistant","isApiErrorMessage":true,"apiErrorStatus":500,"message":{"model":"<synthetic>","content":[{"type":"text","text":"API Error: 500"}]}}`}, false, time.Time{}, ""},
		{"claude, an answer about limits", core.AgentClaude, []string{user, `{"type":"assistant","message":{"model":"claude-sonnet-4-5","content":[{"type":"text","text":"It prints You've hit your usage limit."}]}}`}, false, time.Time{}, ""},

		{"pi", core.AgentPi, []string{piUser, piHit}, true, time.Date(2026, 12, 15, 1, 15, 0, 0, time.UTC), ""},
		{"omp, another model since", core.AgentOmp, []string{piUser, piHit, `{"type":"model_change","modelId":"other"}`}, false, time.Time{}, ""},
		{"pi, gone on since", core.AgentPi, []string{piHit, piUser}, false, time.Time{}, ""},

		{"codex, an error", core.AgentCodex, []string{started, `{"type":"event_msg","timestamp":"2026-12-15T05:00:00Z","payload":{"type":"error","message":"You've hit your usage limit. Try again in 2h."}}`, completed}, true, time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC), ""},
		{"codex, on credits", core.AgentCodex, []string{started, replied, counts(credits("62500.00")), completed}, false, time.Time{}, ""},
		{"codex, broken off with credits left", core.AgentCodex, []string{started, counts(credits("12.50")), aborted}, false, time.Time{}, ""},
		{"codex, stopped by the user", core.AgentCodex, []string{started, counts(full), `{"type":"event_msg","payload":{"type":"turn_aborted","reason":"interrupted"}}`}, false, time.Time{}, ""},
		{"codex, answered with the last of it", core.AgentCodex, []string{started, replied, counts(full), completed}, false, time.Time{}, ""},
		{"codex, out of credits", core.AgentCodex, []string{started, counts(credits("0.00")), aborted}, true, week, ""},
		{"codex, says so itself", core.AgentCodex, []string{started, counts(credits("5.00") + `,"rate_limit_reached_type":"workspace_member_usage_limit_reached"`), completed}, true, week, ""},
		{"codex, no answer", core.AgentCodex, []string{started, counts(full), completed}, true, week, ""},
		{"codex, of two windows the last", core.AgentCodex, []string{started, counts(`"primary":{"used_percent":100,"window_minutes":300,"resets_at":1797800000},"secondary":{"used_percent":100,"window_minutes":10080,"resets_at":1797907322}`), aborted}, true, week, core.WindowWeekly},
		{"codex, at work", core.AgentCodex, []string{started, counts(full)}, false, time.Time{}, ""},

		{"agy", core.AgentAgy, []string{hit}, false, time.Time{}, ""},
	} {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		mustWrite(t, path, strings.Join(c.lines, "\n")+"\n")
		r, err := DefaultRegistry().Open(c.agent, path)
		if err != nil {
			t.Fatal(err)
		}
		got := r.UsageLimit()
		if (got != nil) != c.found || got != nil && (!got.ResetAt.Equal(c.at) || got.Window != c.window || got.Message == "") {
			t.Errorf("%s: %+v, want %v %q", c.name, got, c.at, c.window)
		}
	}
}
