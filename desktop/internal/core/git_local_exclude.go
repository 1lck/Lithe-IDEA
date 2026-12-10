package core

import "context"

// GitLocalExcludePlan returns the text to append to info/exclude for one
// repository-relative path. An empty result means the file already has the rule.
func (c *Client) GitLocalExcludePlan(ctx context.Context, path string, existing []byte) (string, error) {
	request := struct {
		Path           string `json:"path"`
		ExistingBase64 []byte `json:"existingBase64,omitempty"`
	}{Path: path, ExistingBase64: existing}
	var response struct {
		Addition string `json:"addition"`
	}
	if err := c.Execute(ctx, "git.localExcludePlan", request, &response); err != nil {
		return "", err
	}
	return response.Addition, nil
}
