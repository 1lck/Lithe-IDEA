package core

import "context"

// TerminalProviderCandidate is one enabled, platform-ready variant supplied by the trusted host.
type TerminalProviderCandidate struct {
	PluginID   string   `json:"pluginID"`
	ProviderID string   `json:"providerID"`
	VariantID  string   `json:"variantID"`
	Session    string   `json:"session"`
	Surface    string   `json:"surface"`
	Authority  []string `json:"authority"`
	Features   []string `json:"features"`
}

// TerminalProviderPreference may name an entire provider or a specific variant.
type TerminalProviderPreference struct {
	PluginID   string `json:"pluginID"`
	ProviderID string `json:"providerID"`
	VariantID  string `json:"variantID,omitempty"`
}

// ResolveTerminalProviderRequest describes one new session. Only Explicit forbids fallback.
type ResolveTerminalProviderRequest struct {
	Authority        string                      `json:"authority"`
	Session          string                      `json:"session,omitempty"`
	Surface          string                      `json:"surface,omitempty"`
	RequiredFeatures []string                    `json:"requiredFeatures,omitempty"`
	Candidates       []TerminalProviderCandidate `json:"candidates"`
	Explicit         *TerminalProviderPreference `json:"explicit,omitempty"`
	Workspace        *TerminalProviderPreference `json:"workspace,omitempty"`
	User             *TerminalProviderPreference `json:"user,omitempty"`
	Distribution     *TerminalProviderPreference `json:"distribution,omitempty"`
}

// TerminalProviderResolution reports selected, needsSelection or unavailable, never authorization.
type TerminalProviderResolution struct {
	Status   string                      `json:"status"`
	Selected *TerminalProviderCandidate  `json:"selected,omitempty"`
	Choices  []TerminalProviderCandidate `json:"choices,omitempty"`
	Reason   string                      `json:"reason,omitempty"`
}

// ResolveTerminalProvider asks Core to select a whole row without loading code or starting a shell.
func (c *Client) ResolveTerminalProvider(ctx context.Context, request ResolveTerminalProviderRequest) (TerminalProviderResolution, error) {
	// Rust expects arrays, not null. Copy rows before normalizing caller-owned slices.
	rows := make([]TerminalProviderCandidate, len(request.Candidates))
	for i, row := range request.Candidates {
		if row.Features == nil {
			row.Features = []string{}
		}
		rows[i] = row
	}
	request.Candidates = rows
	var result TerminalProviderResolution
	if err := c.Execute(ctx, "terminal.resolveProvider", request, &result); err != nil {
		return TerminalProviderResolution{}, err
	}
	return result, nil
}
