package agents

import (
	"context"
	"encoding/base64"
)

// The four base wire protocols Core plans and decodes for Lithe's global provider list.
const (
	WireProtocolResponses             = "responses"
	WireProtocolChatCompletions       = "chatCompletions"
	WireProtocolAnthropicMessages     = "anthropicMessages"
	WireProtocolGeminiGenerateContent = "geminiGenerateContent"
)

// WireProtocols lists the four base protocols in the UI's segmented-control order.
var WireProtocols = []string{
	WireProtocolChatCompletions,
	WireProtocolResponses,
	WireProtocolAnthropicMessages,
	WireProtocolGeminiGenerateContent,
}

// GlobalEndpoint is an additional protocol endpoint on a global provider.
type GlobalEndpoint struct {
	Protocol string `json:"protocol"`
	BaseURL  string `json:"baseUrl"`
}

// GlobalAccount is one key entry on a global provider. The secret itself lives in the host's
// provider key store under (providerID, accountID) and never crosses into Core.
type GlobalAccount struct {
	ID       string `json:"id"`
	Label    string `json:"label,omitempty"`
	Protocol string `json:"protocol,omitempty"`
}

// GlobalModel is one model a global provider serves.
type GlobalModel struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	ContextWindow uint64 `json:"contextWindow,omitempty"`
	Protocol      string `json:"protocol,omitempty"`
	Selected      bool   `json:"selected,omitempty"`
}

// GlobalIcon describes how a global provider's icon is drawn. Kind is "builtin" or "file".
type GlobalIcon struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Format string `json:"format,omitempty"`
}

// GlobalProvider is one entry of Lithe's global provider list (aiProviders.*).
type GlobalProvider struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	BaseURL       string           `json:"baseUrl"`
	Protocol      string           `json:"protocol"`
	Enabled       *bool            `json:"enabled,omitempty"`
	Endpoints     []GlobalEndpoint `json:"endpoints,omitempty"`
	Accounts      []GlobalAccount  `json:"accounts,omitempty"`
	ActiveAccount string           `json:"activeAccount,omitempty"`
	Icon          *GlobalIcon      `json:"icon,omitempty"`
	// IconPath is populated by Core in answers when Icon.Kind == "file"; never sent back on save.
	IconPath      string        `json:"iconPath,omitempty"`
	SkipTLSVerify bool          `json:"skipTlsVerify,omitempty"`
	FetchModels   *bool         `json:"fetchModels,omitempty"`
	TrialModel    string        `json:"trialModel,omitempty"`
	Models        []GlobalModel `json:"models,omitempty"`
}

// IsEnabled reports whether the provider is enabled (Core defaults omitted enabled to true).
func (p GlobalProvider) IsEnabled() bool {
	return p.Enabled == nil || *p.Enabled
}

// ShouldFetchModels reports whether the provider fetches models from its endpoint (default true).
func (p GlobalProvider) ShouldFetchModels() bool {
	return p.FetchModels == nil || *p.FetchModels
}

// EndpointFor returns the base URL configured for protocol, falling back to BaseURL.
func (p GlobalProvider) EndpointFor(protocol string) string {
	if protocol == "" || protocol == p.Protocol {
		return p.BaseURL
	}
	for _, ep := range p.Endpoints {
		if ep.Protocol == protocol && ep.BaseURL != "" {
			return ep.BaseURL
		}
	}
	return p.BaseURL
}

// EndpointForProtocol returns the base URL the provider has for protocol itself, empty when it has
// none: unlike EndpointFor it never falls back to BaseURL. Core reaches a provider over one wire
// protocol only when that protocol has an endpoint of its own, so a compatibility check uses this.
func (p GlobalProvider) EndpointForProtocol(protocol string) string {
	if protocol == "" {
		return ""
	}
	if protocol == p.Protocol {
		return p.BaseURL
	}
	for _, ep := range p.Endpoints {
		if ep.Protocol == protocol && ep.BaseURL != "" {
			return ep.BaseURL
		}
	}
	return ""
}

// AccountForWire returns the account whose key goes with the endpoint of wire: the account in
// use when it fits that protocol, else one scoped to wire, else one scoped to no protocol. An
// account the user scoped to another protocol never goes to this endpoint, and without a wire or
// an account that fits, it returns "" so no key is sent rather than one that belongs elsewhere.
func (p GlobalProvider) AccountForWire(wire string) string {
	if len(p.Accounts) == 0 || wire == "" {
		return ""
	}
	fits := func(a GlobalAccount) bool { return a.Protocol == "" || a.Protocol == wire }
	if p.ActiveAccount != "" {
		for _, a := range p.Accounts {
			if a.ID == p.ActiveAccount && fits(a) {
				return a.ID
			}
		}
	}
	for _, a := range p.Accounts {
		if a.Protocol == wire {
			return a.ID
		}
	}
	for _, a := range p.Accounts {
		if a.Protocol == "" {
			return a.ID
		}
	}
	return ""
}

// wireGlobalProvider strips read-only fields (such as iconPath) before sending to aiProviders.save,
// which uses deny_unknown_fields.
type wireGlobalProvider struct {
	ID            string           `json:"id"`
	Name          string           `json:"name"`
	BaseURL       string           `json:"baseUrl"`
	Protocol      string           `json:"protocol"`
	Enabled       *bool            `json:"enabled,omitempty"`
	Endpoints     []GlobalEndpoint `json:"endpoints,omitempty"`
	Accounts      []GlobalAccount  `json:"accounts,omitempty"`
	ActiveAccount string           `json:"activeAccount,omitempty"`
	Icon          *GlobalIcon      `json:"icon,omitempty"`
	SkipTLSVerify bool             `json:"skipTlsVerify,omitempty"`
	FetchModels   *bool            `json:"fetchModels,omitempty"`
	TrialModel    string           `json:"trialModel,omitempty"`
	Models        []GlobalModel    `json:"models,omitempty"`
}

func toWireGlobalProvider(p GlobalProvider) wireGlobalProvider {
	return wireGlobalProvider{
		ID:            p.ID,
		Name:          p.Name,
		BaseURL:       p.BaseURL,
		Protocol:      p.Protocol,
		Enabled:       p.Enabled,
		Endpoints:     p.Endpoints,
		Accounts:      p.Accounts,
		ActiveAccount: p.ActiveAccount,
		Icon:          p.Icon,
		SkipTLSVerify: p.SkipTLSVerify,
		FetchModels:   p.FetchModels,
		TrialModel:    p.TrialModel,
		Models:        p.Models,
	}
}

type globalProvidersEnvelope struct {
	Providers []GlobalProvider `json:"providers"`
}

// ListGlobalProviders reads Lithe's global list of custom model providers (aiProviders.list).
func (c *Client) ListGlobalProviders(ctx context.Context) ([]GlobalProvider, error) {
	var out globalProvidersEnvelope
	err := c.core.Execute(ctx, "aiProviders.list", map[string]any{}, &out)
	return out.Providers, err
}

// SaveGlobalProvider adds or updates one provider in Lithe's global list (aiProviders.save).
// Pass previousID when renaming an existing provider. Requires a user-origin context.
func (c *Client) SaveGlobalProvider(ctx context.Context, provider GlobalProvider, previousID string) ([]GlobalProvider, error) {
	params := map[string]any{"provider": toWireGlobalProvider(provider)}
	if previousID != "" {
		params["previousId"] = previousID
	}
	var out globalProvidersEnvelope
	err := c.core.Execute(ctx, "aiProviders.save", params, &out)
	return out.Providers, err
}

// RemoveGlobalProvider removes one provider and its saved icon file (aiProviders.remove).
// Requires a user-origin context.
func (c *Client) RemoveGlobalProvider(ctx context.Context, id string) ([]GlobalProvider, error) {
	var out globalProvidersEnvelope
	err := c.core.Execute(ctx, "aiProviders.remove", map[string]any{"id": id}, &out)
	return out.Providers, err
}

// ReorderGlobalProviders puts the global provider list in the exact order of ids (aiProviders.reorder).
// Requires a user-origin context.
func (c *Client) ReorderGlobalProviders(ctx context.Context, ids []string) ([]GlobalProvider, error) {
	if ids == nil {
		ids = []string{}
	}
	var out globalProvidersEnvelope
	err := c.core.Execute(ctx, "aiProviders.reorder", map[string]any{"ids": ids}, &out)
	return out.Providers, err
}

// SetGlobalProviderIcon saves an image file (PNG, JPEG, ICO, WebP or GIF, up to 256 KiB) as the
// provider's icon, or clears it when data is empty (aiProviders.setIcon). Requires a user-origin context.
func (c *Client) SetGlobalProviderIcon(ctx context.Context, id string, data []byte) ([]GlobalProvider, error) {
	params := map[string]any{"id": id}
	if len(data) > 0 {
		params["data"] = base64.StdEncoding.EncodeToString(data)
	}
	var out globalProvidersEnvelope
	err := c.core.Execute(ctx, "aiProviders.setIcon", params, &out)
	return out.Providers, err
}

// GlobalModelApplied is agentProviders.useGlobalModel's answer: whether the agent's configuration
// changed, the matched wire/CLI protocol and endpoint URL, and any effort or speed Core replaced
// with the new model's default.
type GlobalModelApplied struct {
	Changed    bool               `json:"changed"`
	ProviderID string             `json:"providerId"`
	ModelID    string             `json:"modelId"`
	Wire       string             `json:"wire"`
	Protocol   string             `json:"protocol,omitempty"`
	BaseURL    string             `json:"baseUrl"`
	Replaced   *ProvidersReplaced `json:"replaced,omitempty"`
}

// UseGlobalModel applies a model from Lithe's global custom provider list to an agent through Core
// (agentProviders.useGlobalModel). Key is passed through only to the plugin's edit step and never
// stored in Core files or logs. Requires a user-origin context.
func (c *Client) UseGlobalModel(ctx context.Context, agent, providerID, modelID, key string) (GlobalModelApplied, error) {
	params := map[string]any{
		"agent":      agent,
		"providerId": providerID,
		"modelId":    modelID,
	}
	if key != "" {
		params["key"] = key
	}
	var out GlobalModelApplied
	err := c.core.Execute(ctx, "agentProviders.useGlobalModel", params, &out)
	return out, err
}

// ActivateGlobalModels activates and deactivates models of one provider from Lithe's global list
// for one agent through Core (agentProviders.activateGlobalModels): only activated models join the
// agent's model list, and where the CLI keeps its own list of providers Core also writes them into
// the CLI's entry of the provider. Key is passed through only to the plugin's edit step and never
// stored in Core files or logs. Requires a user-origin context; reports whether anything changed.
func (c *Client) ActivateGlobalModels(ctx context.Context, agent, providerID string, activate, deactivate []string, key string) (bool, error) {
	params := map[string]any{
		"agent":      agent,
		"providerId": providerID,
	}
	if len(activate) > 0 {
		params["activate"] = activate
	}
	if len(deactivate) > 0 {
		params["deactivate"] = deactivate
	}
	if key != "" {
		params["key"] = key
	}
	var out struct {
		Changed bool `json:"changed"`
	}
	err := c.core.Execute(ctx, "agentProviders.activateGlobalModels", params, &out)
	return out.Changed, err
}
