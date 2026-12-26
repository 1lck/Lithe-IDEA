package limit

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func date(year int, month time.Month, day, hour, minute int) time.Time {
	return time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
}

func TestResetTime(t *testing.T) {
	now := date(2026, 12, 17, 3, 45)
	weekly := date(2026, 12, 19, 23, 0)
	for _, c := range []struct {
		text string
		now  time.Time // now, unless given
		want time.Time
		says string // a part of the words for it
	}{
		{text: "resets 11:30am (America/Los_Angeles)", now: date(2026, 12, 15, 16, 0), want: date(2026, 12, 15, 19, 30), says: "11:30am (America/Los_Angeles)"},
		{text: "Rate limit exceeded; resets in 2h 15m", want: now.Add(2*time.Hour + 15*time.Minute), says: "6:00 AM"},
		{text: "429 Too Many Requests\nRetry-After: 120", want: now.Add(2 * time.Minute)},
		{text: "Retry-After: Wed, 23 Dec 2026 02:00:00 GMT", want: date(2026, 12, 23, 2, 0)},
		{text: "Quota resets at 2026-12-19T04:00:00Z", want: date(2026, 12, 19, 4, 0)},
		{text: "resets Dec 19 at 3pm (America/Los_Angeles)", want: weekly},
		{text: "not asked again before Dec 19 15:00 UTC-8", want: weekly},
		{text: "resets Dec 19, at 3:30pm (UTC-8)", want: weekly.Add(30 * time.Minute)},
		{text: "available again on December 19th at 15:00 UTC-8", want: weekly},
		{text: "Rate limit reached, resets in 4d 3h 20m", want: now.Add(4*24*time.Hour + 3*time.Hour + 20*time.Minute), says: "Dec 21"},
		{text: "resets in 2 days", want: now.Add(48 * time.Hour)},
		{text: "Retry-After: 2d", want: now.Add(48 * time.Hour), says: "Dec 19"},
		{text: "resets in 10 months"},
		{text: "try again later"},
		// The day before is over, not a year away; the turn of the year is crossed.
		{text: "resets Dec 16 at 3pm UTC", want: date(2026, 12, 16, 15, 0)},
		{text: "resets Jan 2 at 3pm UTC", now: date(2026, 12, 28, 10, 0), want: date(2027, 1, 2, 15, 0)},
		{text: "resets Dec 30 at 3pm UTC", now: date(2027, 1, 2, 10, 0), want: date(2026, 12, 30, 15, 0)},
		// A time of day that is over is tomorrow's.
		{text: "try again at 3:06 PM.", now: date(2026, 12, 15, 13, 0), want: date(2026, 12, 15, 15, 6), says: "3:06 PM"},
		{text: "try again at 3:06 PM.", now: date(2026, 12, 15, 16, 0), want: date(2026, 12, 16, 15, 6)},
		// The last of several.
		{text: "5-hour limit (resets in 2h) and weekly limit · resets Dec 19 at 3pm (America/Los_Angeles)", want: weekly},
		// What a provider answers.
		{text: `{"type":"usage_limit_reached","resets_at":1797652881,"resets_in_seconds":351075}`, want: time.Unix(1797652881, 0), says: "Dec 19"},
		{text: `{"resets_at":1797400000000}`, want: time.UnixMilli(1797400000000)},
		{text: `{"resets_in_seconds":3600}`, want: now.Add(time.Hour)},
		{text: `{"resets_at":"2026-12-19T12:01:21Z"}`, want: time.Date(2026, 12, 19, 12, 1, 21, 0, time.UTC)},
		{text: `{"retry_after_seconds":900}`, want: now.Add(15 * time.Minute)},
		{text: `{"resets_at":` + strconv.FormatInt(now.Add(-2*time.Hour).Unix(), 10) + `}`, want: now.Add(-2 * time.Hour)},
	} {
		at := now
		if !c.now.IsZero() {
			at = c.now
		}
		words, got := ResetTime(c.text, at)
		if !got.Equal(c.want) || !strings.Contains(words, c.says) {
			t.Errorf("%q\n got %v %q\nwant %v %q", c.text, got, words, c.want, c.says)
		}
	}
}

func TestFromText(t *testing.T) {
	now := date(2026, 12, 17, 3, 45)
	for _, c := range []struct {
		text    string
		isError bool
		found   bool
		window  string
	}{
		{"You've hit your session limit · resets 2:40pm (Asia/Singapore)", false, true, core.WindowSession},
		{"You've hit your 5-hour limit · resets 1:40am (Asia/Singapore)", false, true, core.WindowFiveHours},
		{"API Error: Request rejected (429) · Claude Code: You've hit your weekly limit · resets Dec 19 at 3pm (America/Los_Angeles)", true, true, core.WindowWeekly},
		{"(out of its allowance: not asked again before Dec 19 15:00 UTC-8)", false, true, ""},
		{"Request rejected (429) · Upstream rate limit exceeded", true, true, ""},
		{"Request rejected (429) · Upstream rate limit exceeded", false, false, ""},
		{"Alma checks for usage limit banners at the end of a turn.", false, false, ""},
		{"The network is down", true, false, ""},
		{"", true, false, ""},
	} {
		got := FromText(c.text, now, c.isError)
		if (got != nil) != c.found || got != nil && got.Window != c.window {
			t.Errorf("%q (error %v) reads as %+v", c.text, c.isError, got)
		}
	}
	unpaid := core.UsageLimit{Message: "Insufficient quota: please check your billing and add credits"}
	if !Unpaid(unpaid) {
		t.Error("an empty account passes for a limit that is lifted by waiting")
	}
	unpaid.ResetAt = now
	if Unpaid(unpaid) {
		t.Error("a limit that says when it is over is no matter of money")
	}
}

func TestFromScreen(t *testing.T) {
	now := time.Date(2026, 12, 15, 13, 0, 0, 0, time.FixedZone("CST", 8*3600))
	for name, c := range map[string]struct {
		screen string
		want   time.Time
		found  bool
	}{
		"a wrapped notice over the message box": {"› refactor the model picker\n\n■ You've hit your usage limit. Upgrade to Plus to continue using Codex\n(https://chatgpt.com/explore/plus), or try again at 3:06 PM.\n\n› \n",
			time.Date(2026, 12, 15, 15, 6, 0, 0, now.Location()), true},
		"a message about limits": {"› explain how usage limit detection works\n\nAlma checks for usage limit banners at the end of a turn and parses\nthe reset timestamp so the user can schedule a retry.\n\n› \n", time.Time{}, false},
		"a message sent since":   {"■ You've hit your usage limit, try again at 3:06 PM.\n\n› go on\n\n• Working on it\n\n› \n", time.Time{}, false},
		"another model since":    {"Error: API error (429): {\"type\":\"usage_limit_reached\",\"resets_at\":1797652881}\n\nModel: deepseek-v4.1-flash\n────────\n> \n", time.Time{}, false},
		"no message box":         {"\x1b[31mError: 429 too many requests\x1b[0m\n", time.Time{}, true},
		"nothing":                {"", time.Time{}, false},
	} {
		got := FromScreen(c.screen, now)
		if (got != nil) != c.found || got != nil && !got.ResetAt.Equal(c.want) {
			t.Errorf("%s: %+v, want %v", name, got, c.want)
		}
	}
}

func TestMenuOpen(t *testing.T) {
	menu := "What do you want to do?\n\n ❯ 1. Stop and wait for limit to reset\n   2. Upgrade your plan\n\nEnter to confirm · Esc to cancel"
	if !MenuOpen(menu) || MenuOpen("I would stop and wait for the limit to reset.") {
		t.Error("the menu of a limit is not told from talk of it")
	}
}

func TestWindows(t *testing.T) {
	if got := WindowIn("5-hour limit, daily limit, weekly limit, monthly limit"); got != core.WindowMonthly {
		t.Errorf("of several windows %q is taken", got)
	}
	if got := WindowIn("Rate limit exceeded, resets in 4d 5h"); got != "" {
		t.Errorf("a length of time passes for the window %q", got)
	}
	for raw, want := range map[string]string{"five_hour": core.WindowFiveHours, "5-hour": core.WindowFiveHours, "seven_day_opus": core.WindowWeekly, "7d": core.WindowWeekly,
		"fiveHour": core.WindowFiveHours, "sevenDay": core.WindowWeekly, "one_day": core.WindowDaily, "monthly": core.WindowMonthly, "session": core.WindowSession, "tokens": "", "": ""} {
		if got := WindowNamed(raw); got != want {
			t.Errorf("WindowNamed(%q) = %q, want %q", raw, got, want)
		}
	}
	for minutes, want := range map[float64]string{300: core.WindowFiveHours, 60: core.WindowSession, 1440: core.WindowDaily, 10080: core.WindowWeekly, 43200: core.WindowMonthly, 0: ""} {
		if got := WindowOf(minutes); got != want {
			t.Errorf("WindowOf(%v) = %q, want %q", minutes, got, want)
		}
	}
	if !Longer(core.WindowWeekly, core.WindowFiveHours) || Longer("", core.WindowSession) || Longer(core.WindowDaily, core.WindowDaily) {
		t.Error("the windows are not in the order of their length")
	}
}

func TestIncident(t *testing.T) {
	a, b := core.UsageLimit{Message: "Rate   limit\n exceeded  "}, core.UsageLimit{Message: "rate limit exceeded"}
	if a.Incident() != b.Incident() || a.Incident() != "msg:rate limit exceeded" {
		t.Errorf("one limit has two names: %q and %q", a.Incident(), b.Incident())
	}
}
