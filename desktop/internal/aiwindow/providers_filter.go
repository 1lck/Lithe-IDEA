package aiwindow

import (
	"slices"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// maskDots stand for the characters of an account the mask leaves out.
const maskDots = "•••"

// maskAccount is account with only its first and last characters kept, for a screenshot or a
// shared screen: a quarter of its length from each end, one to three characters. An account of
// three characters or fewer is shown as the dots alone, as keeping any would give most of it away.
func maskAccount(account string) string {
	runes := []rune(account)
	n := len(runes)
	if n <= 3 {
		return maskDots
	}
	keep := min(max(n/4, 1), 3)
	return string(runes[:keep]) + maskDots + string(runes[n-keep:])
}

// accountText is how the window shows an account: as the plugin reported it, or masked while the
// user's switch is on. Only an account is masked; a key is never shown either way.
func (m *Model) accountText(account string) string {
	if m.maskAccounts {
		return maskAccount(account)
	}
	return account
}

// setMaskAccounts turns the mask of accounts on or off. The choice is the window's: it is kept
// in layoutFile when the window closes.
func (m *Model) setMaskAccounts(on bool) { m.maskAccounts = on }

// searchWords are the words of the search field's text, lowercase: a provider matches when each
// of them is in one of the texts the page shows of it.
func searchWords(query string) []string { return strings.Fields(strings.ToLower(query)) }

// matchesWords says every word is in one of texts, whatever the case.
func matchesWords(words []string, texts ...string) bool {
	if len(words) == 0 {
		return true
	}
	lowered := make([]string, 0, len(texts))
	for _, text := range texts {
		if text != "" {
			lowered = append(lowered, strings.ToLower(text))
		}
	}
	for _, word := range words {
		if !slices.ContainsFunc(lowered, func(text string) bool { return strings.Contains(text, word) }) {
			return false
		}
	}
	return true
}

// providerMatches says the provider of agent says every word: by its name, ID, address, model,
// the models the requests used it with, or the name of the agent that configures it. It looks only
// at what the page already read.
func (m *Model) providerMatches(words []string, agent agents.ProvidersAgent, provider agents.ModelProvider) bool {
	p := &m.providers
	texts := []string{provider.Name, provider.ID, provider.BaseURL, provider.Model, m.agentName(agent.Agent), agent.Agent}
	if agent.Provider != nil && agent.Provider.ID == provider.ID && agent.Model != nil {
		// The model the agent uses is the model of the provider it uses.
		texts = append(texts, agent.Model.ID)
	}
	if usage, ok := p.usageOf(agent.Agent, provider); ok {
		for _, model := range usage.models {
			texts = append(texts, model.Key.Model)
		}
	}
	return matchesWords(words, texts...)
}

// providerList is what the Providers page lists of one agent: its providers and the disabled
// ones, which go under a fold.
type providerList struct {
	agent agents.ProvidersAgent
	// shown are the providers of the agent's card; folded are the disabled ones under its fold,
	// which a search does not fold.
	shown, folded []agents.ModelProvider
	// open says the fold shows its providers.
	open bool
}

// visible are the providers the page draws now: those of the card, and the folded ones while the
// fold is open.
func (l providerList) visible() []agents.ModelProvider {
	if l.open {
		return slices.Concat(l.shown, l.folded)
	}
	return l.shown
}

// providerOff says the provider is turned off and is not the one the agent uses: the one in use is
// never folded away.
func providerOff(agent agents.ProvidersAgent, provider agents.ModelProvider) bool {
	if provider.Enabled == nil || *provider.Enabled {
		return false
	}
	return agent.Provider == nil || agent.Provider.ID != provider.ID
}

// providerLists are the agents the page lists, each with its providers as the search field
// leaves them. Without a search every agent is listed, with its disabled providers folded; with
// one only the agents with a provider that matches, and nothing is folded.
func (m *Model) providerLists() []providerList {
	p := &m.providers
	words := searchWords(p.query)
	var lists []providerList
	for _, agent := range p.view.Agents {
		list := providerList{agent: agent, open: p.offOpen[agent.Agent]}
		if agent.MayConfigure && agent.ReadError == "" {
			for _, provider := range agent.Providers {
				switch {
				case len(words) > 0:
					if m.providerMatches(words, agent, provider) {
						list.shown = append(list.shown, provider)
					}
				case providerOff(agent, provider):
					list.folded = append(list.folded, provider)
				default:
					list.shown = append(list.shown, provider)
				}
			}
		}
		if len(words) > 0 && len(list.shown) == 0 {
			continue
		}
		lists = append(lists, list)
	}
	return lists
}

// unmatchedMatching are the requests that went to a provider no agent configures, as the search
// field leaves them: those whose provider, agent or models say every word.
func (m *Model) unmatchedMatching() []providerUsage {
	p := &m.providers
	words := searchWords(p.query)
	unmatched := p.unmatchedUsage()
	if len(words) == 0 {
		return unmatched
	}
	var kept []providerUsage
	for _, usage := range unmatched {
		agent := ""
		if usage.summary.Split != nil {
			agent = usage.summary.Split.Agent
		}
		texts := []string{usage.summary.Key.Provider, agent}
		if agent != "" {
			texts = append(texts, m.agentName(agent))
		}
		for _, model := range usage.models {
			texts = append(texts, model.Key.Model)
		}
		if matchesWords(words, texts...) {
			kept = append(kept, usage)
		}
	}
	return kept
}

// allowanceOf is the allowance the agent of key last reported, as every answer of the requests
// carries it, the Usage page's source too; ok is false for an agent that reported none, or no
// window.
func (p *providersModel) allowanceOf(key string) (agents.RateSnapshot, bool) {
	for _, snapshot := range p.byProvider.limits {
		if snapshot.PluginID+"/"+snapshot.AgentID == key && len(snapshot.Windows) > 0 {
			return snapshot, true
		}
	}
	return agents.RateSnapshot{}, false
}
