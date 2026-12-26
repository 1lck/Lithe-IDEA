package core

import (
	"strconv"
	"strings"
	"time"
)

// The windows a plan counts its allowance in.
const (
	WindowFiveHours = "5h"
	WindowSession   = "session"
	WindowDaily     = "daily"
	WindowWeekly    = "weekly"
	WindowMonthly   = "monthly"
)

// UsageLimit is what a CLI said when its plan or its provider let it do no more.
type UsageLimit struct {
	Message   string    `json:"message"`
	ResetText string    `json:"reset_text,omitempty"` // the CLI's own words for when it is over
	ResetAt   time.Time `json:"reset_at,omitzero"`
	Window    string    `json:"window,omitempty"` // one of the windows above, when known
	SaidAt    time.Time `json:"said_at,omitzero"`
}

// Incident names the limit, so that what was decided about it is not asked again
// each time it is seen.
func (l UsageLimit) Incident() string {
	plain := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	switch {
	case !l.ResetAt.IsZero():
		return "at:" + strconv.FormatInt(l.ResetAt.Unix()/60, 10)
	case plain(l.ResetText) != "":
		return "txt:" + plain(l.ResetText)
	case plain(l.Message) != "":
		return "msg:" + plain(l.Message)
	}
	return ""
}

// Over reports whether the limit is lifted by now. One that does not say when is
// taken to hold for a day.
func (l UsageLimit) Over(now time.Time) bool {
	if l.ResetAt.IsZero() {
		return !l.SaidAt.IsZero() && now.Sub(l.SaidAt) > 24*time.Hour
	}
	return !l.ResetAt.After(now)
}

// ContinueText is the message that takes up a turn a usage limit broke off.
const ContinueText = "Continue"

// ScheduledResume is a message that goes to a conversation by itself at a time.
type ScheduledResume struct {
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
	Auto   bool      `json:"auto,omitempty"` // set for a limit, not chosen by the user
	Window string    `json:"window,omitempty"`
}
