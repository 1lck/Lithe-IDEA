package aiwindow

import (
	"context"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
)

// moreProviders gives the synthetic providers what the Providers page's batch, fold, mask and
// allowance need to show: Alpha a second disabled provider (so its fold holds two), Beta an account
// that looks like an email address and an allowance close to its limit. Alpha already reports an
// allowance.
func moreProviders(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	no := false
	alpha, beta := &source.providers.Agents[0], &source.providers.Agents[1]
	alpha.Providers = append(slices.Clone(alpha.Providers), agents.ModelProvider{
		ID: "lab", Name: "Lab Gateway", BaseURL: "https://lab.example.test/v1", Protocol: "responses", Enabled: &no,
		Origin: agents.OriginConfiguration, Source: alpha.Provider.Source,
	})
	beta.Account = &agents.ProviderAccount{Label: "yao.demo@example.test"}
	source.limits = append(slices.Clone(source.limits), agents.RateSnapshot{
		AtMs: ago(2 * time.Hour), Plan: "Pro", PluginID: testPlugin, AgentID: "beta",
		Windows: []agents.RateWindow{
			{ID: "primary", UsedPercent: 76, WindowMinutes: 300, ResetsAtMs: testNow.Add(90 * time.Minute).UnixMilli()},
			{ID: "secondary", UsedPercent: 31, WindowMinutes: 10080, ResetsAtMs: testNow.Add(5 * 24 * time.Hour).UnixMilli()},
		},
	})
}

// withMoreProviders is moreProviders for a model that has read the providers already: it reads again.
func withMoreProviders(m *Model) {
	moreProviders(m.opts.Source.(*fakeSource))
	m.refresh()
	m.wait()
}

// dropRemoval takes the removal of providers out of what Beta's plugin declares.
func dropRemoval(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	beta := &source.providers.Agents[1]
	beta.Operations = slices.DeleteFunc(slices.Clone(beta.Operations), func(op string) bool { return op == agents.ProviderOpRemove })
}

// withoutRemoval is dropRemoval for a model that has read the providers already: it reads again.
func withoutRemoval(m *Model) {
	dropRemoval(m.opts.Source.(*fakeSource))
	m.refresh()
	m.wait()
}

// removingSource is a fakeSource that carries out the removals of providers it is asked for, as Core
// does, so the next read lacks them, and refuses the call number failOn (counting from 1) with err.
// A refused call is recorded with the others.
type removingSource struct {
	*fakeSource
	failOn int
	err    error
	calls  int
}

func (s *removingSource) ApplyProviders(ctx context.Context, agent string, change agents.ProviderChange) (agents.ProvidersApplied, error) {
	s.mu.Lock()
	s.calls++
	refused := s.calls == s.failOn
	if refused {
		s.providerChanges = append(s.providerChanges, appliedProviderChange{agent, change})
	}
	s.mu.Unlock()
	if refused {
		return agents.ProvidersApplied{}, s.err
	}
	applied, err := s.fakeSource.ApplyProviders(ctx, agent, change)
	if err != nil || change.Op != agents.ProviderOpRemove {
		return applied, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.providers.Agents {
		if s.providers.Agents[i].Agent == agent {
			s.providers.Agents[i].Providers = slices.DeleteFunc(slices.Clone(s.providers.Agents[i].Providers),
				func(provider agents.ModelProvider) bool { return provider.ID == change.ID })
		}
	}
	return applied, nil
}
