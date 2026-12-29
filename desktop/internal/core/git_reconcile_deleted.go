package core

import "context"

type reconcileDeletedChange struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// GitReconcileDeletedSelection asks Core (git.reconcileDeletedSelection) to
// re-read the selected pre-delete entries under the repository write lease and
// unstage only staged additions or copy destinations that are now missing.
//
// Core owns the eligibility rule (A/C, non-conflict, non-directory) and real
// filesystem verification; callers pass the captured pre-delete status entries
// and refresh status afterward on both success and failure.
func (c *Client) GitReconcileDeletedSelection(ctx context.Context, root string, changes []GitChange) ([]string, error) {
	items := make([]reconcileDeletedChange, 0, len(changes))
	for _, change := range changes {
		items = append(items, reconcileDeletedChange{
			Path:   change.Path,
			Status: change.Status,
		})
	}
	payload := struct {
		Root    string                   `json:"root"`
		Changes []reconcileDeletedChange `json:"changes"`
	}{
		Root:    root,
		Changes: items,
	}
	var response struct {
		Unstaged []string `json:"unstaged"`
	}
	if err := c.Execute(ctx, "git.reconcileDeletedSelection", payload, &response); err != nil {
		return nil, err
	}
	return nonNil(response.Unstaged), nil
}
