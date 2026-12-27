package agents

import "context"

// Archive sets or clears Lithe's archive mark without changing the underlying record.
func (c *Client) Archive(ctx context.Context, agent, sessionID string, archived bool) error {
	return c.core.Execute(ctx, "agentSessions.archive", map[string]any{
		"agent": agent, "sessionID": sessionID, "archived": archived,
	}, nil)
}

// SessionFile identifies the version of one recording reviewed for a trash operation.
type SessionFile struct {
	Path          string `json:"path"`
	OtherSessions uint64 `json:"otherSessions"`
	Size          uint64 `json:"size"`
	ModifiedMs    int64  `json:"modifiedMs"`
	Generation    int64  `json:"generation"`
}

// SessionFiles is Lithe's assessment of the complete file set. An omitted permission denies removal.
type SessionFiles struct {
	Files     []SessionFile `json:"files"`
	Trashable bool          `json:"trashable"`
}

// Files rechecks the current sources before a user reviews or confirms removal.
func (c *Client) Files(ctx context.Context, agent, sessionID string) (SessionFiles, error) {
	var result SessionFiles
	err := c.core.Execute(ctx, "agentSessions.files", map[string]any{
		"agent": agent, "sessionID": sessionID,
	}, &result)
	return result, err
}
