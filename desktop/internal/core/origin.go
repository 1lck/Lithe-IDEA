package core

import "context"

// requestOrigin is the origin of one request on the wire (RequestOrigin in the Rust protocol).
type requestOrigin struct {
	// Source is "user" for a request of an action and "background" for an automatic refresh.
	// Core decodes it as an enum, so it never carries another value.
	Source    string `json:"source,omitempty"`
	Trigger   string `json:"trigger,omitempty"`
	Operation string `json:"operation,omitempty"`
}

// requestOriginOf is the origin a request of ctx reports, nil when there is nothing to report.
// An automatic refresh is background even when an action started it: Core keeps the internal
// queries of a background request silent, as the refresh asks.
func requestOriginOf(ctx context.Context) *requestOrigin {
	origin := OriginOf(ctx)
	refresh, _ := ctx.Value(gitRefreshKey{}).(bool)
	switch {
	case origin.Operation == "" && !refresh:
		return nil
	case refresh:
		return &requestOrigin{Source: "background", Trigger: origin.Trigger, Operation: origin.Operation}
	default:
		return &requestOrigin{Source: "user", Trigger: origin.Trigger, Operation: origin.Operation}
	}
}
