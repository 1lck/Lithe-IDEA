package transcript

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"alma-herdr/core"
	"alma-herdr/limit"
)

// limitTail is how much of the end of a transcript is looked at for a limit.
const limitTail = 64 * 1024

// UsageLimit is the limit the conversation stopped at, or nil. It is no longer
// at one once a message was sent after it. agy says it only on its screen.
func (r *Reader) UsageLimit() *core.UsageLimit {
	var read func(func() map[string]any) *core.UsageLimit
	switch r.Agent() {
	case core.AgentClaude:
		read = claudeLimit
	case core.AgentCodex:
		read = codexLimit
	case core.AgentPi, core.AgentOmp:
		read = piLimit
	default:
		return nil
	}
	tail, err := readTail(r.path, limitTail)
	if err != nil {
		return nil
	}
	return read(backwards(tail))
}

// backwards gives the entries of a transcript from the last on, and nil when
// there are no more.
func backwards(tail []byte) func() map[string]any {
	return func() map[string]any {
		for len(tail) > 0 {
			tail = bytes.TrimRight(tail, "\r\n")
			at := bytes.LastIndexByte(tail, '\n') + 1
			line := tail[at:]
			tail = tail[:at]
			var entry map[string]any
			if json.Unmarshal(line, &entry) == nil && entry != nil {
				return entry
			}
		}
		return nil
	}
}

// saidAt is when entry was written: "resets 3pm" is about that day.
func saidAt(entry map[string]any) time.Time {
	if at := parseTime(strField(entry, "timestamp")); !at.IsZero() {
		return at.Local()
	}
	return time.Now()
}

func textOf(content any) string {
	var parts []string
	for _, block := range blocksOf(content) {
		if m := asMap(block); strField(m, "type") == "text" {
			parts = append(parts, strField(m, "text"))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func claudeLimit(next func() map[string]any) *core.UsageLimit {
	for e := next(); e != nil; e = next() {
		if boolField(e, "isSidechain") {
			continue
		}
		switch strField(e, "type") {
		case "user":
			if !boolField(e, "isMeta") && !boolField(e, "isCompactSummary") {
				return nil
			}
		case "assistant":
			message := asMap(e["message"])
			status, _ := floatField(e, "apiErrorStatus")
			limited := boolField(e, "isApiErrorMessage") && (strField(e, "apiError") == "usage_limit_reached" ||
				strField(e, "error") == "rate_limit" || strField(e, "apiErrorType") == "rate_limit_error" || status == 429)
			if !limited && strField(message, "model") != "<synthetic>" {
				return nil
			}
			l := limit.FromText(textOf(message["content"]), saidAt(e), limited)
			if l == nil && limited {
				l = &core.UsageLimit{Message: "Usage limit reached", SaidAt: saidAt(e)}
			}
			if l == nil {
				return nil
			}
			var w exhausted
			w.walk(e["quotaLimits"], "", 0)
			w.walk(asMap(e["apiErrorParams"])["rate_limit_info"], "", 0)
			w.apply(l, saidAt(e))
			return l
		}
	}
	return nil
}

// exhausted is the window without allowance that is over last.
type exhausted struct {
	found   bool
	resetAt time.Time
	minutes float64
	window  string
}

func (w *exhausted) take(resetAt time.Time, minutes float64, window string) {
	longer := !w.found || resetAt.After(w.resetAt) || resetAt.Equal(w.resetAt) &&
		(minutes > w.minutes || minutes == w.minutes && limit.Longer(window, w.window))
	if longer {
		*w = exhausted{found: true, resetAt: resetAt, minutes: minutes, window: window}
	}
}

// apply puts what a provider counts in place of what the notice says.
func (w *exhausted) apply(l *core.UsageLimit, now time.Time) {
	if !w.resetAt.IsZero() {
		l.ResetAt = w.resetAt
		if l.ResetText == "" {
			l.ResetText = limit.Spell(w.resetAt, now)
		}
	}
	if w.window != "" {
		l.Window = w.window
	}
}

// walk looks for windows without allowance in what Claude Code keeps of an
// answer of the API: one window, or several by their names.
func (w *exhausted) walk(v any, name string, depth int) {
	if depth > 3 {
		return
	}
	for _, item := range asSlice(v) {
		w.walk(item, name, depth+1)
	}
	m := asMap(v)
	if m == nil {
		return
	}
	first := func(keys ...string) any {
		for _, k := range keys {
			if v := m[k]; v != nil && v != "" {
				return v
			}
		}
		return nil
	}
	status, _ := first("status").(string)
	used, counted := first("used_percent", "usedPercent").(float64)
	open := false
	switch strings.ToLower(status) {
	case "allowed", "ok", "active":
		open = true
	case "rejected", "limited", "exhausted":
	default:
		open = counted && used < 100
	}
	if !open {
		var at time.Time
		switch raw := first("resetsAt", "resets_at").(type) {
		case float64:
			at = limit.Epoch(raw)
		case string:
			at = parseTime(raw)
		}
		minutes, _ := first("windowMinutes", "window_minutes").(float64)
		window := limit.WindowOf(minutes)
		for _, k := range []string{"rateLimitType", "rate_limit_type", "windowKind", "window_kind", "window", "type"} {
			if window == "" {
				window = limit.WindowNamed(strField(m, k))
			}
		}
		if window == "" {
			window = limit.WindowNamed(name)
		}
		if !at.IsZero() || window != "" {
			w.take(at, minutes, window)
		}
	}
	for k, child := range m {
		switch child.(type) {
		case map[string]any, []any:
			w.walk(child, k, depth+1)
		}
	}
}

// codexLimit reads the end of the last turn. A plan can be used up while Codex
// goes on with credits, so the turn has to have broken off as well.
func codexLimit(next func() map[string]any) *core.UsageLimit {
	aborted, complete, answered := false, false, false
	var counted *core.UsageLimit
	result := func() *core.UsageLimit {
		if answered {
			return nil
		}
		return counted
	}
	for e := next(); e != nil; e = next() {
		payload := asMap(e["payload"])
		kind := strField(payload, "type")
		if strField(e, "type") == "response_item" {
			if kind == "message" && strField(payload, "role") == "assistant" {
				answered = true
			}
		} else if strField(e, "type") == "event_msg" {
			switch kind {
			case "error":
				return limit.FromText(strField(payload, "message"), saidAt(e), true)
			case "turn_aborted":
				reason := strField(payload, "reason")
				if l := limit.FromText(strField(payload, "message")+" "+reason, saidAt(e), true); l != nil {
					return l
				}
				if strings.EqualFold(strings.TrimSpace(reason), "interrupted") {
					return nil // by the user
				}
				aborted = true
			case "task_complete":
				complete = true
				answered = answered || trimSpace(strField(payload, "last_agent_message")) != ""
			case "task_started", "user_message":
				return result()
			case "agent_message":
				answered = true
			case "item_completed":
				answered = answered || strField(asMap(payload["item"]), "type") == "AgentMessage"
			case "token_count":
				limits := asMap(payload["rate_limits"])
				reached := trimSpace(strField(limits, "rate_limit_reached_type")) != "" || boolField(limits, "spend_control_reached")
				if !aborted && !complete || !reached && hasCredits(asMap(limits["credits"])) {
					continue
				}
				l := codexWindow(limits, saidAt(e))
				if l != nil && (reached || aborted) {
					return l
				}
				if counted == nil && !answered {
					counted = l
				}
			}
		}
		if answered && !aborted {
			return nil
		}
	}
	return result()
}

// codexWindow is the limit of the windows Codex counts at all of their allowance.
func codexWindow(limits map[string]any, now time.Time) *core.UsageLimit {
	var w exhausted
	for name, v := range limits {
		m := asMap(v)
		if used, ok := floatField(m, "used_percent"); name == "credits" || !ok || used < 100 {
			continue
		}
		raw, _ := floatField(m, "resets_at")
		minutes, _ := floatField(m, "window_minutes")
		window := limit.WindowOf(minutes)
		if window == "" {
			window = limit.WindowNamed(name)
		}
		w.take(limit.Epoch(raw), minutes, window)
	}
	if !w.found {
		return nil
	}
	l := &core.UsageLimit{Message: "You've hit your usage limit.", SaidAt: now}
	w.apply(l, now)
	return l
}

func hasCredits(credits map[string]any) bool {
	if boolField(credits, "unlimited") {
		return true
	}
	if !boolField(credits, "has_credits") {
		return false
	}
	switch balance := credits["balance"].(type) {
	case float64:
		return balance > 0
	case string:
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimPrefix(trimSpace(balance), "$"), ",", ""), 64)
		return err != nil || n > 0
	}
	return true
}

func piLimit(next func() map[string]any) *core.UsageLimit {
	for e := next(); e != nil; e = next() {
		switch strField(e, "type") {
		case "model_change":
			return nil
		case "message":
			m := asMap(e["message"])
			if strField(m, "role") != "assistant" {
				if role := strField(m, "role"); role == "user" || role == "toolResult" {
					return nil
				}
				continue
			}
			if strField(m, "stopReason") != "error" {
				return nil
			}
			said := strField(m, "errorMessage")
			if said == "" {
				said = textOf(m["content"])
			}
			return limit.FromText(said, saidAt(e), true)
		}
	}
	return nil
}
