package core

import (
	"context"
	"encoding/json"
)

// ActionSearchCandidate is one action's presentation fields in display order.
// Position in the request slice is its opaque identity.
type ActionSearchCandidate struct {
	Texts []string `json:"texts"`
}

// MarshalJSON encodes an empty Texts slice as [] instead of null.
func (c ActionSearchCandidate) MarshalJSON() ([]byte, error) {
	type wire struct {
		Texts []string `json:"texts"`
	}
	return json.Marshal(wire{Texts: nonNil(c.Texts)})
}

// SearchActions matches query against host-localized action presentation text
// through Core's search.actions rule (case-insensitive, NFC-normalized Unicode
// subsequence matching after removing query whitespace). It returns zero-based
// candidate offsets in input order without retaining state or performing I/O.
// Valid indices are strictly less than len(candidates); any out-of-range index
// returned by Core is rejected with CodeInvalidRequest.
func (c *Client) SearchActions(ctx context.Context, query string, candidates []ActionSearchCandidate) ([]int, error) {
	var result struct {
		Indices []int `json:"indices"`
	}
	err := c.Execute(ctx, "search.actions", struct {
		Query      string                  `json:"query"`
		Candidates []ActionSearchCandidate `json:"candidates"`
	}{Query: query, Candidates: nonNil(candidates)}, &result)
	if err != nil {
		return nil, err
	}
	indices := nonNil(result.Indices)
	for _, idx := range indices {
		if idx < 0 || idx >= len(candidates) {
			return nil, &Error{
				Command: "search.actions",
				Code:    CodeInvalidRequest,
				Message: "action search returned an out-of-range index",
			}
		}
	}
	return indices, nil
}
