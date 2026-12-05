package aiwindow

import (
	"context"
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// probedCall is a probe the window asked for: which one, of which agent, and what it carried.
type probedCall struct {
	kind, agent string
	probe       agents.ProviderProbe
}

// FetchProviderModels records the probe and answers probeAnswer, as Core does only for a request
// the user started.
func (f *fakeSource) FetchProviderModels(ctx context.Context, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error) {
	return f.probed(ctx, "FetchProviderModels", agents.ProbeFetchModels, agent, probe)
}

// TestProviderConnection records the probe and answers probeAnswer without its models.
func (f *fakeSource) TestProviderConnection(ctx context.Context, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error) {
	return f.probed(ctx, "TestProviderConnection", agents.ProbeTestConnection, agent, probe)
}

func (f *fakeSource) probed(ctx context.Context, method, kind, agent string, probe agents.ProviderProbe) (agents.ProbeAnswer, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ProbeAnswer{}, err
	}
	f.mu.Lock()
	f.probes = append(f.probes, probedCall{kind, agent, probe})
	err := f.failure(method)
	answer := f.probeAnswer
	f.mu.Unlock()
	if err != nil {
		return agents.ProbeAnswer{}, err
	}
	if err := f.held(ctx, method); err != nil {
		return agents.ProbeAnswer{}, err
	}
	answer.Agent = agent
	if kind != agents.ProbeFetchModels || answer.Result.Category != agents.ProbeOK {
		answer.Models = nil
	}
	return answer, nil
}

// probeCalls are the probes the window asked for, in order.
func (f *fakeSource) probeCalls() []probedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.probes)
}

// answerProbes sets what the next probes answer.
func (f *fakeSource) answerProbes(answer agents.ProbeAnswer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeAnswer = answer
}

// probingProviders gives the synthetic agents what a plugin that lists presets, saves request
// headers and probes reports. Alpha, whose CLI keeps its providers, saves headers: its provider
// "test-provider" reports one header with a value and one read from a variable. Both agents list
// presets of each kind and declare both probes, which answer a list of three models.
func probingProviders(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	presets := []agents.ProviderPreset{
		{ID: "vendor", Name: "Vendor", Description: "The models' own maker.", Kind: agents.PresetVendor,
			BaseURL: "https://api.vendor.example.test/v1", Protocol: "responses", Model: "vendor-large",
			KeyVariable: "VENDOR_API_KEY", HeaderNames: []string{"X-Vendor-Project"}, KeysURL: "https://vendor.example.test/keys"},
		{ID: "hub", Name: "Model Hub", Description: "Many makers behind one key.", Kind: agents.PresetRelay,
			BaseURL: "https://hub.example.test/v1", Protocol: "chat", Model: "hub-default", KeyVariable: "HUB_API_KEY"},
		{ID: "on-device", Name: "On-device server", Kind: agents.PresetLocal, BaseURL: "http://127.0.0.1:11434/v1",
			Protocol: "chat", KeyOptional: true},
		{ID: "own", Name: "Your own endpoint", Protocol: "chat"},
	}
	probes := []string{agents.ProbeFetchModels, agents.ProbeTestConnection}
	source.providers.Agents = slices.Clone(source.providers.Agents)
	alpha, beta := &source.providers.Agents[0], &source.providers.Agents[1]
	alpha.EditsHeaders, alpha.Probes, alpha.Presets = true, probes, presets
	beta.Probes, beta.Presets = probes, presets
	alpha.Providers = slices.Clone(alpha.Providers)
	for i := range alpha.Providers {
		if alpha.Providers[i].ID == "test-provider" {
			alpha.Providers[i].HeaderNames = []string{"X-Team", "X-Region"}
			alpha.Providers[i].Headers = []agents.ProviderHeader{
				{Name: "X-Team", ValueSet: true}, {Name: "X-Region", Variable: "TEST_PROVIDER_REGION"},
			}
		}
	}
	source.probeAnswer = agents.ProbeAnswer{
		Result: agents.ProbeResult{Category: agents.ProbeOK, Status: 200, DurationMs: 182},
		Models: []agents.ProbedModel{
			{ID: "test-model-large", Name: "Test Model Large", ContextWindow: 400000},
			{ID: "test-model-small", ContextWindow: 128000},
			{ID: "test-model-mini"},
		},
	}
}

// withProbingProviders is probingProviders for a model that has read the providers already: it
// reads again.
func withProbingProviders(m *Model) {
	probingProviders(m.opts.Source.(*fakeSource))
	m.refresh()
	m.wait()
}

// protocolPresets are the presets a plugin lists when it offers only the protocols its CLI speaks:
// no kind, no address and no key.
var protocolPresets = []agents.ProviderPreset{
	{ID: "openai-completions", Name: "OpenAI Chat Completions", Protocol: "openai-completions"},
	{ID: "openai-responses", Name: "OpenAI Responses", Protocol: "openai-responses"},
	{ID: "anthropic-messages", Name: "Anthropic Messages", Protocol: "anthropic-messages"},
	{ID: "google-generative-ai", Name: "Google Gemini", Protocol: "google-generative-ai"},
}

// withProtocolPresets gives Alpha the probing providers with only protocol presets.
func withProtocolPresets(m *Model) {
	source := m.opts.Source.(*fakeSource)
	probingProviders(source)
	source.mu.Lock()
	source.providers.Agents[0].Presets = protocolPresets
	source.mu.Unlock()
	m.refresh()
	m.wait()
}
