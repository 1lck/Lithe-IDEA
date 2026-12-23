package core

import (
	"context"
	"encoding/json"
	"slices"
)

// ContributedTerminalProvider keeps Core's complete rows with their reviewed library.
type ContributedTerminalProvider struct {
	ID         string                      `json:"id"`
	Title      string                      `json:"title"`
	Icon       *ContributedIcon            `json:"icon"`
	NativeView PluginNativeView            `json:"nativeView"`
	Candidates []TerminalProviderCandidate `json:"candidates"`
}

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

// Equal compares the whole selection, including list order, not just its IDs.
func (row TerminalProviderCandidate) Equal(other TerminalProviderCandidate) bool {
	return row.PluginID == other.PluginID && row.ProviderID == other.ProviderID &&
		row.VariantID == other.VariantID && row.Session == other.Session && row.Surface == other.Surface &&
		slices.Equal(row.Authority, other.Authority) && slices.Equal(row.Features, other.Features)
}

// AuthorizeTerminalProviderRequest carries current host facts, not manifest permissions.
type AuthorizeTerminalProviderRequest struct {
	Manifest           json.RawMessage           `json:"manifest"`
	HostCapabilities   map[string][]int          `json:"hostCapabilities"`
	PluginID           string                    `json:"pluginID"`
	Version            string                    `json:"version"`
	Enabled            bool                      `json:"enabled"`
	GrantedPermissions []string                  `json:"grantedPermissions"`
	Authority          string                    `json:"authority"`
	Selected           TerminalProviderCandidate `json:"selected"`
	NativeView         PluginNativeView          `json:"nativeView"`
	LoadConsent        bool                      `json:"loadConsent"`
}

type TerminalProviderPlan struct {
	ActivationEvent string                    `json:"activationEvent"`
	NativeView      PluginNativeView          `json:"nativeView"`
	Selected        TerminalProviderCandidate `json:"selected"`
}

// AuthorizeTerminalProvider checks a single load. The plan is not a reusable grant.
func (c *Client) AuthorizeTerminalProvider(ctx context.Context, request AuthorizeTerminalProviderRequest) (TerminalProviderPlan, error) {
	const command = "terminal.authorizeProvider"
	if request.GrantedPermissions == nil {
		request.GrantedPermissions = []string{}
	}
	if request.Selected.Features == nil {
		request.Selected.Features = []string{}
	}
	var result struct {
		Status string                `json:"status"`
		Plan   *TerminalProviderPlan `json:"plan"`
		Error  *MarketplaceRejection `json:"error"`
	}
	if err := c.Execute(ctx, command, request, &result); err != nil {
		return TerminalProviderPlan{}, err
	}
	if result.Status == "rejected" && result.Error != nil {
		return TerminalProviderPlan{}, result.Error
	}
	plan := result.Plan
	if result.Status != "ok" || plan == nil || result.Error != nil || !plan.Selected.Equal(request.Selected) ||
		plan.NativeView != request.NativeView || plan.ActivationEvent != "onTerminalProvider:"+request.Selected.ProviderID {
		return TerminalProviderPlan{}, newParseError(command, "invalid terminal provider plan", "")
	}
	return *plan, nil
}
