package aiwindow

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// originSource is the fake that also keeps the origin of every change the window sent.
type originSource struct {
	*fakeSource
	mu      sync.Mutex
	origins []core.Origin
}

func (s *originSource) keep(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.origins = append(s.origins, core.OriginOf(ctx))
}

func (s *originSource) ApplyLibrary(ctx context.Context, agent string, change agents.LibraryChange) (bool, error) {
	s.keep(ctx)
	return s.fakeSource.ApplyLibrary(ctx, agent, change)
}

func (s *originSource) ApplyProviders(ctx context.Context, agent string, change agents.ProviderChange) (agents.ProvidersApplied, error) {
	s.keep(ctx)
	return s.fakeSource.ApplyProviders(ctx, agent, change)
}

// Core changes the library, an agent's files and its providers only for a request of the user's
// own action, and refuses any other with agentLibrary.userActionRequired. Every change the window
// makes is one: each carries an operation of its own and names what it changes, and the change
// goes through.
func TestChangesAreTheUsersOwnActions(t *testing.T) {
	source := &originSource{fakeSource: newFakeSource()}
	m, log := startedModel(t, source, PageLibrary)

	m.apply(alphaKey, "server:issue-tracker", agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "issue-tracker"})
	settle(t, m)
	m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small")
	settle(t, m)

	if m.library.notice != "" || m.providers.notice != "" {
		t.Fatalf("a change was refused: library %q, providers %q", m.library.notice, m.providers.notice)
	}
	if len(source.changes) != 1 || len(source.providerChanges) != 1 {
		t.Fatalf("Core took %d library and %d provider changes, want one each", len(source.changes), len(source.providerChanges))
	}
	triggers := []string{}
	operations := map[string]bool{}
	for _, origin := range source.origins {
		if origin.Operation == "" {
			t.Fatalf("a change went without the user's action: %+v", origin)
		}
		operations[origin.Operation] = true
		triggers = append(triggers, origin.Trigger)
	}
	if want := []string{"aiWindow.agentLibrary.apply", "aiWindow.agentProviders.apply"}; !slices.Equal(triggers, want) {
		t.Fatalf("triggers = %v, want %v", triggers, want)
	}
	if len(operations) != 2 {
		t.Fatalf("the two changes shared an operation: %v", source.origins)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.failures) != 0 {
		t.Fatalf("logged failures %v", log.failures)
	}
}
