package core

import "context"

// RunContextCandidate is one resolved run configuration offered to
// runConfig.selectContextConfiguration. SourcePath and Symbol are nil when the
// configuration carries none; Disabled marks configurations that must never be
// selected (disabled or unavailable).
type RunContextCandidate struct {
	ID         string  `json:"id"`
	SourcePath *string `json:"sourcePath,omitempty"`
	Symbol     *string `json:"symbol,omitempty"`
	Generated  bool    `json:"generated"`
	Disabled   bool    `json:"disabled"`
}

// RunContextSelectionRequest is the payload of
// runConfig.selectContextConfiguration. Candidates must remain in display order.
type RunContextSelectionRequest struct {
	SourcePath           string                `json:"sourcePath"`
	Symbol               string                `json:"symbol"`
	PreferredID          *string               `json:"preferredId"`
	CaseInsensitivePaths bool                  `json:"caseInsensitivePaths"`
	Candidates           []RunContextCandidate `json:"candidates"`
}

func cloneStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

// SelectRunContextConfiguration delegates matching a provider-supplied entrypoint
// identity against effective run configurations to Rust Core's pure payload
// command runConfig.selectContextConfiguration.
//
// An enabled preferred match wins, followed by edited entries over generated
// ones, preserving Candidates order on ties. matched is false when no candidate
// qualifies.
func (c *Client) SelectRunContextConfiguration(ctx context.Context, request RunContextSelectionRequest) (id string, matched bool, err error) {
	const command = "runConfig.selectContextConfiguration"
	candidates := make([]RunContextCandidate, len(request.Candidates))
	for i, cand := range request.Candidates {
		candidates[i] = RunContextCandidate{
			ID:         cand.ID,
			SourcePath: cloneStringPtr(cand.SourcePath),
			Symbol:     cloneStringPtr(cand.Symbol),
			Generated:  cand.Generated,
			Disabled:   cand.Disabled,
		}
	}
	normalized := RunContextSelectionRequest{
		SourcePath:           request.SourcePath,
		Symbol:               request.Symbol,
		PreferredID:          cloneStringPtr(request.PreferredID),
		CaseInsensitivePaths: request.CaseInsensitivePaths,
		Candidates:           candidates,
	}
	var response struct {
		ConfigurationID *string `json:"configurationId"`
	}
	if err := c.Execute(ctx, command, normalized, &response); err != nil {
		return "", false, err
	}
	if response.ConfigurationID == nil {
		return "", false, nil
	}
	if *response.ConfigurationID == "" {
		return "", false, newParseError(command, "runConfig.selectContextConfiguration returned an empty configurationId", "")
	}
	return *response.ConfigurationID, true, nil
}
