package githubapi

import (
	"encoding/json"
	"errors"
)

// InboxItem is one normalized listRepositoryInbox entry. The repository is
// supplied by the request, not inferred from the entry's browser URL.
type InboxItem struct {
	Kind               string   `json:"kind"`
	Number             uint64   `json:"number"`
	Title              string   `json:"title"`
	URL                string   `json:"url"`
	Author             User     `json:"author"`
	Assignees          []string `json:"assignees"`
	RequestedReviewers []string `json:"requestedReviewers"`
	Labels             []string `json:"labels"`
	Viewer             string   `json:"viewer"`
	UpdatedAt          string   `json:"updatedAt"`
	ReviewStatus       string   `json:"reviewStatus"`
	Partial            bool     `json:"partial"`
}

func DecodeRepositoryInbox(raw json.RawMessage) ([]InboxItem, error) {
	var items []InboxItem
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	if items == nil {
		return nil, errors.New("missing repository inbox")
	}
	for _, item := range items {
		if item.Number == 0 || (item.Kind != "pullRequest" && item.Kind != "issue") {
			return nil, errors.New("invalid repository inbox entry")
		}
	}
	return items, nil
}
