package core

import "context"

// The editor's file tab limit: how many file tabs stay open, and which one closes when another
// opens past it. Core resolves the stored settings (editor.tabLimit.resolve) and picks the
// documents to close (editor.tabLimit.plan); the host reports its documents and closes exactly
// what Core returns.

// The closing policies Core resolves a stored policy to.
const (
	// TabPolicyRecent closes the least recently used tab; it is the default.
	TabPolicyRecent = "recent"
	// TabPolicyOldest closes the tab opened first.
	TabPolicyOldest = "oldest"
)

// TabLimitStored is the tab limit as the host persists it.
type TabLimitStored struct {
	// Limit is nil for the default; 0 means no limit and a negative value counts as 0.
	Limit *int `json:"limit"`
	// Policy is a policy name; "" and names Core does not know resolve to TabPolicyRecent.
	Policy string `json:"policy,omitempty"`
}

// TabLimit is the effective tab limit and the defaults a host restores.
type TabLimit struct {
	// Limit is the most file tabs open at once; 0 means no limit.
	Limit         int    `json:"limit"`
	Policy        string `json:"policy"`
	DefaultLimit  int    `json:"defaultLimit"`
	DefaultPolicy string `json:"defaultPolicy"`
}

// ResolveTabLimit returns the effective tab limit of stored.
func (c *Client) ResolveTabLimit(ctx context.Context, stored TabLimitStored) (TabLimit, error) {
	var result TabLimit
	err := c.Execute(ctx, "editor.tabLimit.resolve", stored, &result)
	return result, err
}

// TabLimitDocument is what Core needs to know of one open document.
type TabLimitDocument struct {
	// ID is the host's document ID; lower IDs were opened earlier.
	ID int `json:"id"`
	// LastUsed is the host's usage clock at the document's last use; higher is more recent.
	LastUsed uint64 `json:"lastUsed"`
	// Tabbed is false for a document without an editor tab (behind a Diff tab or a preview),
	// which neither counts toward the limit nor closes.
	Tabbed bool `json:"tabbed"`
	// The protections: a pinned tab, unsaved changes, a save under way and an input method
	// composition under way each keep the document open.
	Pinned    bool `json:"pinned,omitempty"`
	Dirty     bool `json:"dirty,omitempty"`
	Saving    bool `json:"saving,omitempty"`
	Composing bool `json:"composing,omitempty"`
}

// TabLimitPlanRequest asks which documents to close so the open file tabs fit the limit.
type TabLimitPlanRequest struct {
	TabLimitStored
	// Keep is the document just opened or given a tab, which never closes; nil for none.
	Keep *int `json:"keep,omitempty"`
	// Documents are all of the project's open documents; never nil.
	Documents []TabLimitDocument `json:"documents"`
}

// TabLimitPlan is Core's answer: the effective settings and the documents to close, in order.
type TabLimitPlan struct {
	Limit  int    `json:"limit"`
	Policy string `json:"policy"`
	Close  []int  `json:"close"`
}

// PlanTabLimit returns the documents to close so the open file tabs fit the limit.
func (c *Client) PlanTabLimit(ctx context.Context, request TabLimitPlanRequest) (TabLimitPlan, error) {
	if request.Documents == nil {
		request.Documents = []TabLimitDocument{}
	}
	var result TabLimitPlan
	err := c.Execute(ctx, "editor.tabLimit.plan", request, &result)
	return result, err
}
