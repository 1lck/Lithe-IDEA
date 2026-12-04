package aiwindow

import (
	"context"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// providerRef names the provider of an agent whose ID is id.
type providerRef struct{ agent, id string }

// removeBlock is why a provider cannot be removed together with others, or noBlock.
type removeBlock int

const (
	noBlock removeBlock = iota
	// blockActive: the agent uses the provider, which Core refuses to remove.
	blockActive
	// blockBuiltIn: the CLI has the provider built in.
	blockBuiltIn
	// blockUnsupported: the agent's plugin does not declare removing providers, or it may not be changed.
	blockUnsupported
)

// unremovable is why the provider of agent cannot be removed together with others, noBlock when it
// can: its plugin does not declare removing providers, the CLI has it built in, or the agent uses it
// now, which Core refuses to remove.
func unremovable(agent agents.ProvidersAgent, provider agents.ModelProvider) removeBlock {
	switch {
	case !agent.MayConfigure || !agent.Supports(agents.ProviderOpRemove):
		return blockUnsupported
	case provider.BuiltIn:
		return blockBuiltIn
	case agent.Provider != nil && agent.Provider.ID == provider.ID:
		return blockActive
	}
	return noBlock
}

// blockText says why a provider cannot be ticked, in the window's language.
func blockText(lang i18n.Language, block removeBlock) string {
	switch block {
	case blockActive:
		return i18n.Shared(lang, "desktop.aiWindow.providers.pick.active")
	case blockBuiltIn:
		return i18n.Shared(lang, "desktop.aiWindow.providers.pick.builtIn")
	case blockUnsupported:
		return i18n.Shared(lang, "desktop.aiWindow.providers.pick.unsupported")
	}
	return ""
}

// pickable says the provider of agent can be ticked now: nothing keeps it from being removed, and
// no change of it is still running.
func (p *providersModel) pickable(agent agents.ProvidersAgent, provider agents.ModelProvider) bool {
	return unremovable(agent, provider) == noBlock && !p.busy(providerItem(agent.Agent, provider.ID))
}

// isTicked says the provider is ticked.
func (p *providersModel) isTicked(agent, id string) bool { return p.ticked[providerRef{agent, id}] }

// tick ticks or unticks a provider.
func (p *providersModel) tick(agent, id string, on bool) {
	ref := providerRef{agent, id}
	if !on {
		delete(p.ticked, ref)
		return
	}
	if p.ticked == nil {
		p.ticked = map[providerRef]bool{}
	}
	p.ticked[ref] = true
}

// clearTicks unticks every provider.
func (p *providersModel) clearTicks() { p.ticked = nil }

// prunePicked drops the ticks of providers the read that just came in no longer lists, or that can
// not be removed any more: a removal that ended, or an agent that began to use one.
func (p *providersModel) prunePicked() {
	for ref := range p.ticked {
		keep := false
		if agent, ok := p.providersAgent(ref.agent); ok {
			for _, provider := range agent.Providers {
				if provider.ID == ref.id {
					keep = unremovable(agent, provider) == noBlock
					break
				}
			}
		}
		if !keep {
			delete(p.ticked, ref)
		}
	}
}

// pickableProviders are the providers the page draws now that can be ticked, in the page's order.
// A provider under a closed fold, or left out by the search, is not among them: it is not on the
// page, so the select-all box does not tick it and a removal does not take it.
func (m *Model) pickableProviders() []providerRef {
	p := &m.providers
	var refs []providerRef
	for _, list := range m.providerLists() {
		for _, provider := range list.visible() {
			if p.pickable(list.agent, provider) {
				refs = append(refs, providerRef{list.agent.Agent, provider.ID})
			}
		}
	}
	return refs
}

// tickedProviders are the providers ticked that the page draws now and that can still be removed,
// in the page's order.
func (m *Model) tickedProviders() []providerRef {
	var refs []providerRef
	for _, ref := range m.pickableProviders() {
		if m.providers.ticked[ref] {
			refs = append(refs, ref)
		}
	}
	return refs
}

// tickAllProviders ticks every provider the page draws that can be ticked, or, when on is false, none.
func (m *Model) tickAllProviders(on bool) {
	p := &m.providers
	if !on {
		p.clearTicks()
		return
	}
	for _, ref := range m.pickableProviders() {
		p.tick(ref.agent, ref.id, true)
	}
}

// toggleOff opens the fold of the agent's disabled providers or closes it.
func (p *providersModel) toggleOff(agent string) {
	if p.offOpen == nil {
		p.offOpen = map[string]bool{}
	}
	p.offOpen[agent] = !p.offOpen[agent]
}

// providerLabel is a provider's name, else its ID, as the page names it.
func providerLabel(provider agents.ModelProvider) string {
	if provider.Name != "" {
		return provider.Name
	}
	return provider.ID
}

// removalText is the question over the removal of refs: the agents and, for each, the providers
// that go.
func (m *Model) removalText(refs []providerRef) string {
	lang := m.lang()
	var lines []string
	for _, agent := range m.providers.view.Agents {
		var names []string
		for _, ref := range refs {
			if ref.agent != agent.Agent {
				continue
			}
			for _, provider := range agent.Providers {
				if provider.ID == ref.id {
					names = append(names, providerLabel(provider))
				}
			}
		}
		if len(names) == 0 {
			continue
		}
		lines = append(lines, i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removeLine", map[string]string{
			"agent":     m.agentName(agent.Agent),
			"providers": strings.Join(names, i18n.Shared(lang, "desktop.aiWindow.library.separator")),
		}))
	}
	return strings.Join(lines, "\n") + "\n\n" + i18n.Shared(lang, "desktop.aiWindow.providers.batch.removeNote")
}

// askRemoveTicked asks before it removes the ticked providers, naming each agent and the providers
// of it that go.
func (m *Model) askRemoveTicked() {
	refs := m.tickedProviders()
	if len(refs) == 0 {
		return
	}
	lang := m.lang()
	title := plural(len(refs), i18n.Shared(lang, "desktop.aiWindow.providers.batch.removeTitleOne"),
		i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removeTitle", map[string]string{"count": count(uint64(len(refs)))}))
	m.ask(title, m.removalText(refs), i18n.Shared(lang, "desktop.aiWindow.library.remove"), func() { m.removeProviders(refs) })
}

// removeProviders removes the providers of refs from their agents' files, one after the other, in
// one background job with each marked busy until it ends. It stops at the first that fails: the
// ones before it are gone, the others stay, and the read that follows shows which, with the code
// of the failure over the page.
func (m *Model) removeProviders(refs []providerRef) {
	p := &m.providers
	items := make([]string, 0, len(refs))
	for _, ref := range refs {
		items = append(items, providerItem(ref.agent, ref.id))
	}
	p.runMany(m, items, "agentProviders.apply", func(ctx context.Context, source Source) error {
		for _, ref := range refs {
			if _, err := source.ApplyProviders(ctx, ref.agent, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: ref.id}); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		m.record("aiWindow.providers.removeProviders")
		lang := m.lang()
		title := plural(len(refs), i18n.Shared(lang, "desktop.aiWindow.providers.batch.removedOne"),
			i18n.SharedFormat(lang, "desktop.aiWindow.providers.batch.removed", map[string]string{"count": count(uint64(len(refs)))}))
		// The first change of a configuration Core did not back up yet waits for the read, so that
		// its toast can say the configuration before is kept, as a single change's does.
		for _, ref := range refs {
			if !m.hasBackup(ref.agent) {
				if p.toasts == nil {
					p.toasts = map[string]string{}
				}
				p.toasts[ref.agent] = title
				return
			}
		}
		m.written(title)
	})
}
