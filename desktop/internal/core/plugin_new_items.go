package core

import (
	"context"
	"encoding/json"
)

// ContributedNewItem is one template offered in a workspace folder's New menu.
// Core resolves localized titles and orders these alongside the other contributions.
type ContributedNewItem struct {
	PluginIndex int              `json:"pluginIndex"`
	PluginID    string           `json:"pluginID"`
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Function    string           `json:"function"`
	Kind        string           `json:"kind"`
	Order       int              `json:"order"`
	Icon        *ContributedIcon `json:"icon"`
	Variants    []NewItemVariant `json:"variants"`
}

// NewItemVariant is one option in the name prompt.
type NewItemVariant struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// NewItemProposal is either a portable suffix and optional file body, or a
// validation message for the name field. The provider cannot set a workspace root.
type NewItemProposal struct {
	Path  string  `json:"path"`
	Text  *string `json:"text"`
	Error string  `json:"error"`
}

// DecodeNewItemProposal checks the result against the original manifest kind.
func (c *Client) DecodeNewItemProposal(ctx context.Context, kind string, raw json.RawMessage) (NewItemProposal, error) {
	const command = "plugins.newItems.decode"
	var answer struct {
		Status string                `json:"status"`
		Result *NewItemProposal      `json:"result"`
		Error  *MarketplaceRejection `json:"error"`
	}
	if len(raw) == 0 {
		raw = json.RawMessage("null")
	}
	if err := c.Execute(ctx, command, struct {
		Kind   string          `json:"kind"`
		Result json.RawMessage `json:"result"`
	}{kind, raw}, &answer); err != nil {
		return NewItemProposal{}, err
	}
	if answer.Status == "rejected" && answer.Error != nil {
		return NewItemProposal{}, answer.Error
	}
	if answer.Status != "ok" || answer.Result == nil {
		return NewItemProposal{}, newParseError(command, "new-item proposal check returned an invalid outcome", "")
	}
	return *answer.Result, nil
}
