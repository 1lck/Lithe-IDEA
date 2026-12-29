package pluginservice

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

func TestSearchProviderRegistrationAndLifecycle(t *testing.T) {
	service, _, workspace, _ := openWorkbenchService(t)
	changes := 0
	service.OnSearchProvidersChanged = func(root string) {
		if root == workspace.Path {
			changes++
		}
	}

	// Registering without a running session fails with preconditionFailed.
	if _, refusal := respond(t, service, "a", "workspace/registerSearchProvider",
		`{`+contextJSONOf(workspace)+`,"id":"endpoints","title":"Endpoints","function":"search.endpoints"}`); refusal == nil || refusal.Code != CodePreconditionFailed {
		t.Fatalf("no session = %+v", refusal)
	}

	session := &BackendSession{
		host:      service.Host,
		PluginID:  "a",
		Session:   pluginbackend.Session{ID: "session-a"},
		functions: map[string]bool{"search.endpoints": true, "search.other": true},
		waiters:   map[string]chan core.BackendEvent{},
		done:      make(chan struct{}),
		changed:   make(chan struct{}),
		ready:     true,
	}
	service.Host.mu.Lock()
	service.Host.sessions["a"] = session
	service.Host.mu.Unlock()

	// Unregistered function fails with preconditionFailed.
	if _, refusal := respond(t, service, "a", "workspace/registerSearchProvider",
		`{`+contextJSONOf(workspace)+`,"id":"endpoints","title":"Endpoints","function":"search.missing"}`); refusal == nil || refusal.Code != CodePreconditionFailed {
		t.Fatalf("missing function = %+v", refusal)
	}

	// Register with defaults (icon -> "search", includeInAll -> true).
	result, refusal := respond(t, service, "a", "workspace/registerSearchProvider",
		`{`+contextJSONOf(workspace)+`,"id":"endpoints","title":"Endpoints","function":"search.endpoints"}`)
	if refusal != nil {
		t.Fatalf("register: %+v", refusal)
	}
	var registered struct {
		SubscriptionID string `json:"subscriptionID"`
	}
	if err := json.Unmarshal(result, &registered); err != nil || registered.SubscriptionID == "" {
		t.Fatalf("result = %s", result)
	}
	providers := service.SearchProviders(workspace.Path)
	if len(providers) != 1 || providers[0].Title != "Endpoints" || providers[0].Icon != "search" || !providers[0].IncludeInAll {
		t.Fatalf("providers = %+v", providers)
	}
	if changes != 1 {
		t.Fatalf("changes = %d, want 1", changes)
	}

	// Duplicate ID for the same plugin and context is rejected.
	if _, refusal = respond(t, service, "a", "workspace/registerSearchProvider",
		`{`+contextJSONOf(workspace)+`,"id":"endpoints","title":"Endpoints 2","function":"search.endpoints"}`); refusal == nil || refusal.Code != CodePreconditionFailed {
		t.Fatalf("duplicate = %+v", refusal)
	}

	// Register up to the per-plugin limit (8 total), then the 9th fails with limitExceeded.
	for i := 1; i < maxSearchProvidersPerPlugin; i++ {
		body := fmt.Sprintf(`{%s,"id":"p-%d","title":"Provider %d","function":"search.other","icon":"services","includeInAll":false}`, contextJSONOf(workspace), i, i)
		if _, refusal = respond(t, service, "a", "workspace/registerSearchProvider", body); refusal != nil {
			t.Fatalf("register %d: %+v", i, refusal)
		}
	}
	if _, refusal = respond(t, service, "a", "workspace/registerSearchProvider",
		`{`+contextJSONOf(workspace)+`,"id":"p-overflow","title":"Overflow","function":"search.other"}`); refusal == nil || refusal.Code != CodeLimitExceeded {
		t.Fatalf("overflow = %+v", refusal)
	}

	// Another plugin cannot dispose plugin a's subscription; plugin a can.
	respond(t, service, "b", "subscriptions/dispose", `{"subscriptionID":"`+registered.SubscriptionID+`"}`)
	if got := len(service.SearchProviders(workspace.Path)); got != maxSearchProvidersPerPlugin {
		t.Fatalf("foreign dispose changed count to %d", got)
	}
	if _, refusal = respond(t, service, "a", "subscriptions/dispose", `{"subscriptionID":"`+registered.SubscriptionID+`"}`); refusal != nil {
		t.Fatalf("owner dispose: %+v", refusal)
	}
	if got := len(service.SearchProviders(workspace.Path)); got != maxSearchProvidersPerPlugin-1 {
		t.Fatalf("after dispose count = %d, want %d", got, maxSearchProvidersPerPlugin-1)
	}
}
