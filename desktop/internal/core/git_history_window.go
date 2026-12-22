package core

import "context"

// GitHistoryWindowMaxCommits matches Rust Core's MAX_WINDOW_COMMITS bound for
// git.historyWindow.
const GitHistoryWindowMaxCommits = 5000

// GitHistoryWindowMergeResult is the plan returned by git.historyWindow's
// mergePage operation.
type GitHistoryWindowMergeResult struct {
	Append  []int `json:"append"`
	HasMore bool  `json:"hasMore"`
}

// GitHistoryWindowSelection is the retained selection returned by
// git.historyWindow's reconcileSelection operation.
type GitHistoryWindowSelection struct {
	Selected []string `json:"selected"`
	Focused  string   `json:"focused"`
	Anchor   string   `json:"anchor"`
}

type historyWindowRefreshRequest struct {
	Operation      string `json:"operation"`
	LoadedCount    int    `json:"loadedCount"`
	PageSize       int    `json:"pageSize"`
	PreserveLoaded bool   `json:"preserveLoaded"`
}

type historyWindowRefreshResponse struct {
	Limit *int `json:"limit"`
}

type historyWindowExtendRequest struct {
	Operation   string   `json:"operation"`
	Previous    []string `json:"previous"`
	Page        []string `json:"page"`
	CanContinue bool     `json:"canContinue"`
}

type historyWindowExtendResponse struct {
	ExtensionLimit *int `json:"extensionLimit"`
}

type historyWindowMergeRequest struct {
	Operation   string   `json:"operation"`
	Window      []string `json:"window"`
	Page        []string `json:"page"`
	PageHasMore bool     `json:"pageHasMore"`
}

type historyWindowMergeWireResponse struct {
	Append  []*int `json:"append"`
	HasMore *bool  `json:"hasMore"`
}

type historyWindowReconcileRequest struct {
	Operation string   `json:"operation"`
	Window    []string `json:"window"`
	Selected  []string `json:"selected"`
	Focused   *string  `json:"focused,omitempty"`
	Anchor    *string  `json:"anchor,omitempty"`
}

type historyWindowReconcileWireResponse struct {
	Selected []*string `json:"selected"`
	Focused  *string   `json:"focused"`
	Anchor   *string   `json:"anchor"`
}

func optionalWindowString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func derefWindowString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// GitHistoryWindowRefreshPlan asks Core (git.historyWindow, refreshPlan) for
// the first-page limit to read on refresh so a deep loaded window does not
// shrink when preserveLoaded is true. Pure payload-only call.
func (c *Client) GitHistoryWindowRefreshPlan(ctx context.Context, loadedCount, pageSize int, preserveLoaded bool) (int, error) {
	if loadedCount < 0 || pageSize < 0 {
		return 0, &Error{Command: "git.historyWindow", Code: CodeInvalidRequest, Message: "History window counts must be non-negative."}
	}
	var raw historyWindowRefreshResponse
	err := c.Execute(ctx, "git.historyWindow", historyWindowRefreshRequest{
		Operation:      "refreshPlan",
		LoadedCount:    loadedCount,
		PageSize:       pageSize,
		PreserveLoaded: preserveLoaded,
	}, &raw)
	if err != nil {
		return 0, err
	}
	if raw.Limit == nil || *raw.Limit <= 0 || *raw.Limit > GitHistoryWindowMaxCommits {
		return 0, newParseError("git.historyWindow", "refreshPlan returned an invalid limit", "")
	}
	return *raw.Limit, nil
}

// GitHistoryWindowExtendPlan asks Core (git.historyWindow, extendPlan) how many
// additional commits to read after a refreshed first page so new commits at the
// head do not evict the previous tail. Pure payload-only call.
func (c *Client) GitHistoryWindowExtendPlan(ctx context.Context, previous, page []string, canContinue bool) (int, error) {
	var raw historyWindowExtendResponse
	err := c.Execute(ctx, "git.historyWindow", historyWindowExtendRequest{
		Operation:   "extendPlan",
		Previous:    nonNil(previous),
		Page:        nonNil(page),
		CanContinue: canContinue,
	}, &raw)
	if err != nil {
		return 0, err
	}
	if raw.ExtensionLimit == nil || *raw.ExtensionLimit < 0 || *raw.ExtensionLimit > GitHistoryWindowMaxCommits {
		return 0, newParseError("git.historyWindow", "extendPlan returned an invalid extensionLimit", "")
	}
	return *raw.ExtensionLimit, nil
}

// GitHistoryWindowMergePage asks Core (git.historyWindow, mergePage) which
// positions in page are new relative to window and whether more history can
// follow. Pure payload-only call.
func (c *Client) GitHistoryWindowMergePage(ctx context.Context, window, page []string, pageHasMore bool) (GitHistoryWindowMergeResult, error) {
	var raw historyWindowMergeWireResponse
	err := c.Execute(ctx, "git.historyWindow", historyWindowMergeRequest{
		Operation:   "mergePage",
		Window:      nonNil(window),
		Page:        nonNil(page),
		PageHasMore: pageHasMore,
	}, &raw)
	if err != nil {
		return GitHistoryWindowMergeResult{}, err
	}
	if raw.Append == nil || raw.HasMore == nil {
		return GitHistoryWindowMergeResult{}, newParseError("git.historyWindow", "mergePage returned incomplete fields", "")
	}
	indices := make([]int, len(raw.Append))
	prev := -1
	for i, item := range raw.Append {
		if item == nil || *item < 0 || *item >= len(page) || *item <= prev {
			return GitHistoryWindowMergeResult{}, newParseError("git.historyWindow", "mergePage returned invalid append indices", "")
		}
		indices[i] = *item
		prev = *item
	}
	return GitHistoryWindowMergeResult{
		Append:  indices,
		HasMore: *raw.HasMore,
	}, nil
}

// GitHistoryWindowReconcileSelection asks Core (git.historyWindow,
// reconcileSelection) which selected, focused, and anchor commit identities
// survive after a refresh, falling back to the first loaded commit. Pure
// payload-only call.
func (c *Client) GitHistoryWindowReconcileSelection(ctx context.Context, window, selected []string, focused, anchor string) (GitHistoryWindowSelection, error) {
	var raw historyWindowReconcileWireResponse
	err := c.Execute(ctx, "git.historyWindow", historyWindowReconcileRequest{
		Operation: "reconcileSelection",
		Window:    nonNil(window),
		Selected:  nonNil(selected),
		Focused:   optionalWindowString(focused),
		Anchor:    optionalWindowString(anchor),
	}, &raw)
	if err != nil {
		return GitHistoryWindowSelection{}, err
	}
	return decodeHistoryWindowReconcile(raw)
}

func decodeHistoryWindowReconcile(raw historyWindowReconcileWireResponse) (GitHistoryWindowSelection, error) {
	if raw.Selected == nil {
		return GitHistoryWindowSelection{}, newParseError("git.historyWindow", "reconcileSelection returned null selected list", "")
	}
	selectedOut := make([]string, len(raw.Selected))
	for i, item := range raw.Selected {
		if item == nil {
			return GitHistoryWindowSelection{}, newParseError("git.historyWindow", "reconcileSelection returned null selected element", "")
		}
		selectedOut[i] = *item
	}
	return GitHistoryWindowSelection{
		Selected: selectedOut,
		Focused:  derefWindowString(raw.Focused),
		Anchor:   derefWindowString(raw.Anchor),
	}, nil
}
