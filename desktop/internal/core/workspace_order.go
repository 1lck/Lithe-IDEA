package core

import "context"

// WorkspaceOrderEntry describes one natively enumerated directory sibling sent
// to workspace.orderEntries.
type WorkspaceOrderEntry struct {
	Name        string `json:"name"`
	IsDirectory bool   `json:"isDirectory"`
}

type workspaceOrderResult struct {
	Order []*int `json:"order"`
}

// OrderWorkspaceEntries orders natively enumerated directory siblings with Core's
// IDEA natural file-name comparator (workspace.orderEntries). Directories precede
// files when directoriesFirst is true; ties preserve request order. Returns a
// permutation of zero-based indices into entries.
func (c *Client) OrderWorkspaceEntries(ctx context.Context, entries []WorkspaceOrderEntry, directoriesFirst bool) ([]int, error) {
	var result workspaceOrderResult
	err := c.Execute(ctx, "workspace.orderEntries", struct {
		Entries          []WorkspaceOrderEntry `json:"entries"`
		DirectoriesFirst bool                  `json:"directoriesFirst"`
	}{
		Entries:          nonNil(entries),
		DirectoriesFirst: directoriesFirst,
	}, &result)
	if err != nil {
		return nil, err
	}
	return validateWorkspaceEntryOrder(result.Order, len(entries))
}

func validateWorkspaceEntryOrder(raw []*int, n int) ([]int, error) {
	if raw == nil || len(raw) != n {
		return nil, newParseError("workspace.orderEntries", "entry order returned an invalid permutation", "")
	}
	order := make([]int, n)
	for i, item := range raw {
		if item == nil {
			return nil, newParseError("workspace.orderEntries", "entry order returned an invalid permutation", "")
		}
		order[i] = *item
	}
	if !isIndexPermutation(order, n) {
		return nil, newParseError("workspace.orderEntries", "entry order returned an invalid permutation", "")
	}
	return order, nil
}

func isIndexPermutation(order []int, n int) bool {
	if len(order) != n {
		return false
	}
	seen := make([]bool, n)
	for _, idx := range order {
		if idx < 0 || idx >= n || seen[idx] {
			return false
		}
		seen[idx] = true
	}
	return true
}
