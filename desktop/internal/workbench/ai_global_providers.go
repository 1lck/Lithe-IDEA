package workbench

import (
	"context"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
)

// Commit messages, pull request descriptions and inline edits can call a provider of AI
// management's global list (matrix id ai-commit-generation). The user adds the provider, its
// address, models and key once, in AI management; Settings › AI › Generation stores only its id
// and, optionally, a model. Everything else is read from the list and the provider key store at
// the moment of a generation, so an edit in AI management applies at once and the key is never
// copied into the settings.

// globalProviderList reads AI management's global list; *agents.Client is one.
type globalProviderList interface {
	ListGlobalProviders(ctx context.Context) ([]agents.GlobalProvider, error)
}

// providerKeyReader reads one stored provider key; *credentials.ProviderKeyStore is one.
type providerKeyReader interface {
	Get(ctx context.Context, providerID, accountID string) (string, bool, error)
}

// generationWire is the protocol generation reaches p over for a model that names modelWire
// ("" for none): the model's own protocol, else the provider's, else the first other endpoint
// generation can call. "" means generation cannot reach the model at all, such as a provider
// that only speaks Gemini.
func generationWire(p agents.GlobalProvider, modelWire string) string {
	if modelWire != "" {
		if ai.GenerationProtocol(modelWire) && p.EndpointForProtocol(modelWire) != "" {
			return modelWire
		}
		return ""
	}
	if ai.GenerationProtocol(p.Protocol) && p.BaseURL != "" {
		return p.Protocol
	}
	for _, ep := range p.Endpoints {
		if ai.GenerationProtocol(ep.Protocol) && ep.BaseURL != "" {
			return ep.Protocol
		}
	}
	return ""
}

// generationModels are the models of p generation can call: the models the user selected in AI
// management, or all of them when none is selected, that a protocol generation speaks reaches.
func generationModels(p agents.GlobalProvider) []agents.GlobalModel {
	selected := false
	for _, m := range p.Models {
		selected = selected || m.Selected
	}
	var out []agents.GlobalModel
	for _, m := range p.Models {
		if (m.Selected || !selected) && generationWire(p, m.Protocol) != "" {
			out = append(out, m)
		}
	}
	return out
}

// generationDefaultModel is the model generation uses when the choice names none: the provider's
// trial model when generation can call it, else its first model generation can call.
func generationDefaultModel(p agents.GlobalProvider, models []agents.GlobalModel) string {
	for _, m := range models {
		if m.ID == p.TrialModel {
			return m.ID
		}
	}
	if len(models) > 0 {
		return models[0].ID
	}
	return ""
}

// globalGenerationOffer is p as the Generation page offers it. It carries no address or key.
func globalGenerationOffer(p agents.GlobalProvider) settingswindow.AIGlobalProvider {
	models := generationModels(p)
	offer := settingswindow.AIGlobalProvider{
		ID: p.ID, Name: p.Name, DefaultModel: generationDefaultModel(p, models),
		Usable: p.IsEnabled() && generationWire(p, "") != "" && len(models) > 0,
	}
	for _, m := range models {
		offer.Models = append(offer.Models, settingswindow.AIGlobalModel{ID: m.ID, Name: m.Name})
	}
	return offer
}

// globalGenerationOffers reads the global list for the Generation page, off the window thread.
func globalGenerationOffers(list globalProviderList) func(context.Context) ([]settingswindow.AIGlobalProvider, error) {
	if list == nil {
		return nil
	}
	return func(ctx context.Context) ([]settingswindow.AIGlobalProvider, error) {
		providers, err := list.ListGlobalProviders(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]settingswindow.AIGlobalProvider, 0, len(providers))
		for _, p := range providers {
			out = append(out, globalGenerationOffer(p))
		}
		return out, nil
	}
}

// aiGlobalGenerationOffers is the reader of the Generation page's global providers, nil without
// an agent kernel. It is made on the window thread.
func (a *App) aiGlobalGenerationOffers() func(context.Context) ([]settingswindow.AIGlobalProvider, error) {
	if a.agentKernel == nil {
		return nil
	}
	return globalGenerationOffers(a.agentKernel)
}

// resolveGlobalProvider is the provider generation calls for the global provider id and model
// (model "" for the provider's default), read now from the list and the key store. A provider
// that cannot be used reports why with an *ai.UnavailableError and never falls back to another.
func resolveGlobalProvider(ctx context.Context, list globalProviderList, keys providerKeyReader, id, model string) (ai.Provider, error) {
	if list == nil {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableMissing}
	}
	providers, err := list.ListGlobalProviders(ctx)
	if err != nil {
		return ai.Provider{}, err
	}
	var p agents.GlobalProvider
	found := false
	for _, candidate := range providers {
		if candidate.ID == id {
			p, found = candidate, true
			break
		}
	}
	if !found || !p.IsEnabled() {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableMissing}
	}
	if generationWire(p, "") == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableProtocol}
	}
	models := generationModels(p)
	if model == "" {
		model = generationDefaultModel(p, models)
	}
	if model == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableModel}
	}
	// A model the provider no longer lists is still sent, over the provider's protocol: the user
	// chose it, and the provider answers whether it serves it.
	modelWire := ""
	for _, m := range p.Models {
		if m.ID == model {
			modelWire = m.Protocol
			break
		}
	}
	wire := generationWire(p, modelWire)
	if wire == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableProtocol}
	}
	account := p.AccountForWire(wire)
	if account == "" || keys == nil {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableKey}
	}
	key, ok, err := keys.Get(ctx, p.ID, account)
	if err != nil || !ok || key == "" {
		return ai.Provider{}, &ai.UnavailableError{Reason: ai.UnavailableKey}
	}
	name := p.Name
	if name == "" {
		name = p.ID
	}
	return ai.Provider{
		Source: "global", Name: name, Endpoint: p.EndpointForProtocol(wire), Model: model,
		Protocol: wire, Authentication: ai.ProtocolAuthentication(wire), APIKey: key,
		SkipTLSVerify: p.SkipTLSVerify,
	}, nil
}

// aiGenerationSelection is the provider the stored choice names, read on the window thread and
// handed to the background work: a global provider resolved when the work runs, or the AI CLI
// sources in the order generation tries them.
func (a *App) aiGenerationSelection() ai.Selection {
	choice := a.aiGenerationSettings()
	if id, ok := settingswindow.GlobalProviderID(choice.Provider); ok {
		var list globalProviderList
		if a.agentKernel != nil {
			list = a.agentKernel
		}
		var keys providerKeyReader
		if a.providerKeys != nil {
			keys = a.providerKeys
		}
		model := choice.Model
		return ai.Selection{Resolve: func(ctx context.Context) (ai.Provider, error) {
			return resolveGlobalProvider(ctx, list, keys, id, model)
		}}
	}
	return ai.Selection{Sources: a.aiGenerationSources()}
}
