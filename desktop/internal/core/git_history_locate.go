package core

import "context"

// GitHistoryLocateRequest asks Core (git.historyLocate) to advance a history
// walk until Target is loaded, MaxPages is spent, or history ends.
type GitHistoryLocateRequest struct {
	Root        string `json:"root"`
	Reference   string `json:"reference,omitempty"`
	Order       string `json:"order,omitempty"`
	Target      string `json:"target"`
	Cursor      string `json:"cursor,omitempty"`
	ResumeToken string `json:"resumeToken,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	MaxPages    int    `json:"maxPages,omitempty"`
}

// GitHistoryLocateResponse holds the whole pages read by git.historyLocate
// together with the continuation state needed to keep paging the walk.
type GitHistoryLocateResponse struct {
	Found          bool        `json:"found"`
	Commits        []GitCommit `json:"commits"`
	NextCursor     string      `json:"nextCursor,omitempty"`
	ResumeToken    string      `json:"resumeToken,omitempty"`
	HistoryChanged bool        `json:"historyChanged,omitempty"`
	HasMore        bool        `json:"hasMore"`
	PagesLoaded    int         `json:"pagesLoaded"`
}

// GitHistoryLocate runs git.historyLocate against the repository at request.Root.
// It starts Git and blocks; call it from a background goroutine.
func (c *Client) GitHistoryLocate(ctx context.Context, request GitHistoryLocateRequest) (GitHistoryLocateResponse, error) {
	var response GitHistoryLocateResponse
	if err := c.Execute(ctx, "git.historyLocate", request, &response); err != nil {
		return GitHistoryLocateResponse{}, err
	}
	response.Commits = nonNil(response.Commits)
	for i := range response.Commits {
		response.Commits[i].ParentHashes = nonNil(response.Commits[i].ParentHashes)
	}
	return response, nil
}
