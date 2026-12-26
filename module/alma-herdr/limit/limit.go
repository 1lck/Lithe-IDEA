// Package limit reads the notices of a coding CLI that its usage limit is
// reached: what was reached, and when it is lifted. The rules are Alma's
// (server-go/internal/herdr/pane_health.go).
package limit

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
)

const (
	// spoken is the word a notice may put before "limit".
	spoken = `(?:(?:monthly|weekly|daily|\d+-hour|session)\s+)?(?:usage\s+)?limit`
	// room is what a window is of.
	room = `(?:usage\s+|rate\s+)?(?:limit|quota|allowance|window)`
	// and joins the parts of a length of time.
	and = `(?:\s*(?:,\s*and\b|,|\band\b)\s*|\s+)?`
)

var (
	// strong are notices no talk about usage limits reads like.
	strong = regexp.MustCompile(`(?i)(?:^|[\s■⚠✕✗•·│:(])(?:you['’]ve hit your ` + spoken + `\b|you have hit your ` + spoken + `\b|(?:claude\s+|codex\s+)?(?:\d+-hour\s+)?usage limit reached\b|\d+-hour limit reached\b|(?:monthly|weekly|daily) limit reached\b|usage_limit_reached\b|out of (?:its|your) allowance\b)`)
	// failed are the ones that count in what is known to be an error.
	failed = regexp.MustCompile(`(?i)(?:usage_limit_reached|rate_limit_exceeded|rate_limit_error|usage limit reached|hit your ` + spoken + `|(?:monthly|weekly|daily) limit reached|out of (?:its|your) allowance|quota exceeded|insufficient_quota|too many requests|429\b.*(?:rate|limit|quota|rejected|too many|allowance))`)
	// marked are lines of a screen that say themselves that they are an error.
	marked  = regexp.MustCompile(`(?i)^(?:[■⚠✕✗!]\s*|(?:api\s+)?error:\s*).*(?:rate limit|usage limit|quota exceeded|too many requests|out of (?:its|your) allowance|429\b|hit your ` + spoken + `)`)
	billing = regexp.MustCompile(`(?i)(?:insufficient[_\s]quota|out of credits|credit balance is too low|insufficient (?:balance|credits?)|billing hard limit|check your (?:plan and )?billing)`)

	windows = []struct {
		window string
		words  *regexp.Regexp
	}{
		{core.WindowMonthly, regexp.MustCompile(`(?i)\b(?:monthly|30[- ]?days?\s+` + room + `|per[- ]?month)\b`)},
		{core.WindowWeekly, regexp.MustCompile(`(?i)\b(?:weekly|7[- ]?days?\s+` + room + `|per[- ]?week)\b`)},
		{core.WindowDaily, regexp.MustCompile(`(?i)\b(?:daily|24[- ]?(?:hours?|hrs?)\s+` + room + `|per[- ]?day)\b`)},
		{core.WindowFiveHours, regexp.MustCompile(`(?i)\b(?:5[- ]?(?:hours?|hrs?)|5h\s+` + room + `)\b`)},
		{core.WindowSession, regexp.MustCompile(`(?i)\b(?:session\s+` + room + `|\d+[- ]?(?:hours?|hrs?)\s+` + room + `)\b`)},
	}

	retryAfterDate = regexp.MustCompile(`(?i)\bretry[-_\s]?after\s*[:=]\s*([A-Z][a-z]{2},\s+\d{1,2}\s+[A-Z][a-z]{2}\s+\d{4}\s+\d{2}:\d{2}:\d{2}\s+GMT)`)
	retryAfter     = regexp.MustCompile(`(?i)\bretry[-_\s]?after\s*[:=]\s*(\d+(?:\.\d+)?)\s*(ms|s|sec|secs|seconds?|m|min|mins|minutes?|h|hr|hrs|hours?|d|days?)?\b`)
	jsonResetsAt   = regexp.MustCompile(`(?i)"resets_?at"\s*:\s*(\d{9,13})\b`)
	jsonResetsDate = regexp.MustCompile(`(?i)"resets_?at"\s*:\s*"([^"]+)"`)
	jsonResetsIn   = regexp.MustCompile(`(?i)"(?:resets_in_seconds|retry_after_seconds)"\s*:\s*(\d+(?:\.\d+)?)\b`)
	resetIn        = regexp.MustCompile(`(?i)\b(?:try again|resets?)\s+in\s+(?:(\d+)\s*(?:days?|d)\b` + and + `)?(?:(\d+)\s*(?:hours?|hrs?|h)\b` + and + `)?(?:(\d+)\s*(?:minutes?|mins?|m)\b` + and + `)?(?:(\d+)\s*(?:seconds?|secs?|s)\b)?`)
	resetAt        = regexp.MustCompile(`(?i)\b(?:try again\s+(?:at|on|before|after)|not asked again\s+(?:before|until|after|at)|available again\s+(?:at|on|after|before)|resets?(?:\s+(?:at|on))?)\s+(\d{4}-\d{2}-\d{2}[T ]\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?(?:[+-]\d{2}:?\d{2})?|[A-Za-z]{3,9}\s+\d{1,2}(?:st|nd|rd|th)?(?:,\s*\d{4})?(?:,?\s+at)?,?\s+(?:\d{1,2}:\d{2}(?:\s*(?:am|pm))?|\d{1,2}\s*(?:am|pm))|\d{1,2}(?::\d{2})?\s*(?:am|pm)|\d{1,2}:\d{2})(?:\s*(?:\(([^)]+)\)|((?:UTC|GMT)(?:[+-]\d{1,2}(?::?\d{2})?)?|Z)\b))?`)
	fixedZone      = regexp.MustCompile(`(?i)^(?:UTC|GMT)(?:\s*([+-])\s*(\d{1,2})(?::?(\d{2}))?)?$`)
	ordinal        = regexp.MustCompile(`(\d+)(?:st|nd|rd|th)\b`)
	dateAt         = regexp.MustCompile(`(?i),?\s+at\s+`)

	// Rows of a screen: the message box, a message sent before, a change of model.
	liveRow  = regexp.MustCompile(`^[>❯›]\s*$`)
	sentRow  = regexp.MustCompile(`^[>❯›]\s+\S`)
	modelRow = regexp.MustCompile(`(?i)^(?:(?:default\s+|session-only\s+)?model:\s+\S|model\s+changed\s+to\b|set\s+model\s+to\b)`)
	// menuRow is the choice of the menu Claude Code opens at a limit that waits it
	// out: "1. Stop and wait for limit to reset".
	menuRow = regexp.MustCompile(`(?im)^[ \t]*(?:[❯›>][ \t]*)?[0-9]{1,2}[.)][ \t]+stop and wait\b.*\blimit\b`)

	escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)
)

// MenuOpen reports whether screen shows the menu Claude Code opens at a limit.
// It takes the keys, so it has to go before a message is typed.
func MenuOpen(screen string) bool { return menuRow.MatchString(escapes.ReplaceAllString(screen, "")) }

// Unpaid reports whether l is about money and says nothing of when it is over:
// waiting does not lift it.
func Unpaid(l core.UsageLimit) bool { return l.ResetAt.IsZero() && billing.MatchString(l.Message) }

// WindowIn is the window text speaks of, the longest when there are several.
func WindowIn(text string) string {
	for _, w := range windows {
		if w.words.MatchString(text) {
			return w.window
		}
	}
	return ""
}

// WindowNamed is the window a provider calls raw, such as "five_hour".
func WindowNamed(raw string) string {
	name := strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToLower(strings.TrimSpace(raw)))
	for _, w := range []struct {
		window string
		names  string // the whole of the name
		parts  string // a part of it
	}{
		{core.WindowMonthly, "thirtyday 30d month", "monthly thirty_day 30_day"},
		{core.WindowWeekly, "sevenday 7d week", "weekly seven_day 7_day"},
		{core.WindowDaily, "oneday 1d 24h day", "daily one_day 24_hour"},
		{core.WindowFiveHours, "5h fivehour", "five_hour 5_hour"},
		{core.WindowSession, "", "session"},
	} {
		for _, n := range strings.Fields(w.names) {
			if name == n {
				return w.window
			}
		}
		for _, part := range strings.Fields(w.parts) {
			if strings.Contains(name, part) {
				return w.window
			}
		}
	}
	return ""
}

// WindowOf is the window that is minutes long.
func WindowOf(minutes float64) string {
	const day = 24 * 60
	switch {
	case minutes >= 25*day:
		return core.WindowMonthly
	case minutes >= 5*day:
		return core.WindowWeekly
	case minutes >= day:
		return core.WindowDaily
	case minutes >= 240 && minutes <= 360:
		return core.WindowFiveHours
	case minutes > 0:
		return core.WindowSession
	}
	return ""
}

// Longer reports whether window a is longer than b.
func Longer(a, b string) bool {
	rank := func(window string) int {
		for i, w := range windows {
			if w.window == window {
				return len(windows) - i
			}
		}
		return 0
	}
	return rank(a) > rank(b)
}

// Spell is t as a notice words it, with the day when that is not today.
func Spell(t, now time.Time) string {
	t = t.In(now.Location())
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("3:04 PM")
	}
	return t.Format("Jan 2 3:04 PM")
}

// FromText reads a notice. isError says that text is known to be an error; else
// only words nobody else uses count.
func FromText(text string, now time.Time, isError bool) *core.UsageLimit {
	text = strings.TrimSpace(escapes.ReplaceAllString(text, ""))
	if text == "" || !strong.MatchString(text) && !(isError && failed.MatchString(text)) {
		return nil
	}
	message := text
	if r := []rune(message); len(r) > 280 {
		message = strings.TrimSpace(string(r[:280])) + "…"
	}
	l := &core.UsageLimit{Message: message, Window: WindowIn(text), SaidAt: now}
	l.ResetText, l.ResetAt = ResetTime(text, now)
	return l
}

// rule reports whether a row of a screen is a line drawn across it.
func rule(row string) bool {
	return len([]rune(row)) >= 4 && strings.Trim(row, "─━═-_╭╮╰╯┌┐└┘│") == ""
}

// FromScreen reads the notice above the message box of a CLI. A message sent
// after it, or another model chosen, makes it one of the past.
func FromScreen(screen string, now time.Time) *core.UsageLimit {
	rows := strings.Split(escapes.ReplaceAllString(screen, ""), "\n")
	for i := range rows {
		rows[i] = strings.TrimSpace(rows[i])
	}
	end := len(rows)
	for i := len(rows) - 1; i >= max(0, len(rows)-10); i-- {
		if liveRow.MatchString(rows[i]) {
			end = i
			break
		}
	}
	var above []string // the rows over the message box, the nearest first
	for i := end - 1; i >= 0 && len(above) < 12; i-- {
		row := rows[i]
		if row == "" || rule(row) {
			continue
		}
		if sentRow.MatchString(row) || modelRow.MatchString(row) {
			break
		}
		above = append(above, row)
	}
	for i, row := range above {
		isError := marked.MatchString(row)
		if !isError && !strong.MatchString(row) {
			continue
		}
		// The rows after it hold the rest of a notice that was wrapped.
		notice := strings.TrimLeft(row, "■⚠✕✗•·│ ")
		for j := i - 1; j >= max(0, i-3) && !strings.HasPrefix(above[j], "Tip:"); j-- {
			notice += " " + above[j]
		}
		if l := FromText(notice, now, isError); l != nil {
			return l
		}
	}
	return nil
}

// ResetTime finds when a limit is lifted in what a CLI or its provider says of
// it, and the words for it. Of several times it is the last: until then one of
// the limits holds.
func ResetTime(text string, now time.Time) (string, time.Time) {
	var words, unread string
	var at time.Time
	take := func(w string, t time.Time) {
		switch {
		case t.IsZero():
			if unread == "" {
				unread = w
			}
		case at.IsZero() || t.After(at):
			words, at = w, t
		}
	}
	takeTime := func(t time.Time) { take(Spell(t, now), t.In(now.Location())) }
	seconds := func(raw string) time.Duration {
		n, _ := strconv.ParseFloat(raw, 64)
		return time.Duration(math.Round(n*1000)) * time.Millisecond
	}

	exact := false
	for _, m := range jsonResetsAt.FindAllStringSubmatch(text, -1) {
		n, _ := strconv.ParseFloat(m[1], 64)
		takeTime(Epoch(n))
		exact = true
	}
	for _, m := range jsonResetsDate.FindAllStringSubmatch(text, -1) {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(m[1])); err == nil {
			takeTime(t)
			exact = true
		}
	}
	if !exact {
		for _, m := range jsonResetsIn.FindAllStringSubmatch(text, -1) {
			if d := seconds(m[1]); d > 0 {
				takeTime(now.Add(d))
			}
		}
	}
	for _, m := range retryAfterDate.FindAllStringSubmatch(text, -1) {
		if t, err := time.Parse(time.RFC1123, m[1]); err == nil {
			takeTime(t)
		}
	}
	for _, m := range retryAfter.FindAllStringSubmatch(text, -1) {
		d := seconds(m[1])
		switch unit := strings.ToLower(m[2]); {
		case unit == "ms":
			d /= 1000
		case strings.HasPrefix(unit, "d"):
			d *= 24 * 60 * 60
		case strings.HasPrefix(unit, "h"):
			d *= 60 * 60
		case strings.HasPrefix(unit, "m"):
			d *= 60
		}
		if d > 0 {
			takeTime(now.Add(d))
		}
	}
	for _, m := range resetIn.FindAllStringSubmatch(text, -1) {
		var d time.Duration
		for i, unit := range []time.Duration{24 * time.Hour, time.Hour, time.Minute, time.Second} {
			n, _ := strconv.Atoi(m[i+1])
			d += time.Duration(n) * unit
		}
		if d > 0 {
			takeTime(now.Add(d))
		}
	}
	for _, m := range resetAt.FindAllStringSubmatch(text, -1) {
		take(clockTime(m[1], m[2]+m[3], now))
	}
	if at.IsZero() {
		return unread, at
	}
	return words, at
}

// Epoch is the time raw counts seconds, or milliseconds, to since 1970.
func Epoch(raw float64) time.Time {
	switch {
	case !(raw > 0) || math.IsInf(raw, 0):
		return time.Time{}
	case raw >= 1e12:
		return time.UnixMilli(int64(math.Round(raw)))
	}
	return time.UnixMilli(int64(math.Round(raw * 1000)))
}

// zone is the time zone called name, such as "Asia/Shanghai" or "UTC-8".
func zone(name string) *time.Location {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, "Z") {
		return time.UTC
	}
	if m := fixedZone.FindStringSubmatch(name); m != nil {
		hours, _ := strconv.Atoi(m[2])
		minutes, _ := strconv.Atoi(m[3])
		offset := (hours*60 + minutes) * 60
		if m[1] == "-" {
			offset = -offset
		}
		return time.FixedZone(name, offset)
	}
	if name == "" {
		return nil
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return nil
}

var clocks = []string{"3:04 PM", "3:04PM", "3 PM", "3PM", "15:04"}

// clockTime reads a time the way people write one: "3:06 PM", "Dec 19 at 3pm",
// "2026-12-16 11:30". It gives the words back with the zone they are in.
func clockTime(raw, zoneName string, now time.Time) (string, time.Time) {
	raw, words, loc := strings.TrimSpace(raw), strings.TrimSpace(raw), now.Location()
	if l := zone(zoneName); l != nil {
		loc, words = l, words+" ("+strings.TrimSpace(zoneName)+")"
	}
	here := now.In(loc)
	plain := dateAt.ReplaceAllString(ordinal.ReplaceAllString(raw, "$1"), " ")
	plain = strings.ToUpper(strings.Join(strings.Fields(plain), " "))

	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(layout, plain, loc); err == nil {
			return words, t
		}
	}
	for _, month := range []string{"Jan 2", "January 2"} {
		for _, clock := range clocks {
			for _, year := range []string{", 2006 ", " 2006 "} {
				if t, err := time.ParseInLocation(month+year+clock, plain, loc); err == nil {
					return words, t
				}
			}
			for _, space := range []string{" ", ", "} {
				t, err := time.ParseInLocation(month+space+clock, plain, loc)
				if err != nil {
					continue
				}
				// Without a year it is the nearest such day, sooner over than far ahead.
				t = time.Date(here.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc)
				if t.Before(here.AddDate(0, 0, -45)) {
					t = t.AddDate(1, 0, 0)
				} else if t.After(here.AddDate(0, 0, 180)) {
					t = t.AddDate(-1, 0, 0)
				}
				return words, t
			}
		}
	}
	for _, clock := range clocks {
		if t, err := time.ParseInLocation(clock, plain, loc); err == nil {
			t = time.Date(here.Year(), here.Month(), here.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if !t.After(here.Add(-2 * time.Minute)) {
				t = t.AddDate(0, 0, 1)
			}
			return words, t
		}
	}
	return words, time.Time{}
}
