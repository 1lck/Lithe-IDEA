package core

import "context"

// WorkspaceOrderEntry describes one natively enumerated directory sibling sent
// to workspace.orderEntries.
type WorkspaceOrderEntry struct {
	Name        string `json:"name"`
	IsDirectory bool   `json:"isDirectory"`
}

// OrderWorkspaceEntries orders natively enumerated directory siblings with Core's
// IDEA natural file-name comparator (workspace.orderEntries). Directories precede
// files when directoriesFirst is true; ties preserve request order. Returns a
// permutation of zero-based indices into entries.
func (c *Client) OrderWorkspaceEntries(ctx context.Context, entries []WorkspaceOrderEntry, directoriesFirst bool) ([]int, error) {
	var result struct {
		Order []int `json:"order"`
	}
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
	order := nonNil(result.Order)
	if !isIndexPermutation(order, len(entries)) {
		return nil, &Error{
			Command: "workspace.orderEntries",
			Code:    CodeInvalidRequest,
			Message: "entry order returned an invalid permutation",
		}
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
