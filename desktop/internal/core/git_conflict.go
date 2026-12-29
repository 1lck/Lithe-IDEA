package core

import "context"

// GitConflictMarkers returns repository-relative paths whose staged text contains
// conflict markers. Core scans the index, not the working tree or an editor buffer;
// editor.find supplies positions in an immutable current-buffer snapshot.
func (c *Client) GitConflictMarkers(ctx context.Context, root string) ([]string, error) {
	var result struct {
		Paths []string `json:"paths"`
	}
	err := c.Execute(ctx, "git.conflictMarkers", struct {
		Root string `json:"root"`
	}{root}, &result)
	return result.Paths, err
}
