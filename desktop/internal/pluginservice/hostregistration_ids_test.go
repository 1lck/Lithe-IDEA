package pluginservice

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

// Registration IDs and function IDs are Core's rule (plugin-editor registration
// decoding); the host keeps no copy of it. A malformed ID or function ID is
// invalid params before the host asks whether the session registered the
// function, so a plugin learns the shape is wrong rather than that a function
// is missing. The cases are the edges of Core's contract fixtures.
func TestEditorRegistrationsRefuseMalformedIDsBeforeTheSessionCheck(t *testing.T) {
	service, workspace := openDecodedEditorService(t, &fakeWorkbench{})
	service.Host.mu.Lock()
	service.Host.sessions["a"] = &BackendSession{
		host: service.Host, PluginID: "a", Session: pluginbackend.Session{ID: "session-a"},
		functions: map[string]bool{"requests.collect": true, "keys.hover": true},
		waiters:   map[string]chan core.BackendEvent{}, done: make(chan struct{}), changed: make(chan struct{}), ready: true,
	}
	service.Host.mu.Unlock()
	actions := func(id, function string) string {
		return `{` + contextJSONOf(workspace) + `,"id":"` + id + `","function":"` + function + `","selector":{"fileExtensions":["http"]}}`
	}
	providers := func(id, function string) string {
		return `{` + contextJSONOf(workspace) + `,"id":"` + id + `","selector":{"fileExtensions":["properties"]},"providers":{"hover":{"function":"` + function + `"}}}`
	}
	for _, registration := range []struct {
		method   string
		body     func(id, function string) string
		function string
	}{
		{"editor/registerActions", actions, "requests.collect"},
		{"editor/registerProviders", providers, "keys.hover"},
	} {
		malformed := map[string]string{
			"empty ID":            registration.body("", registration.function),
			"129-byte ID":         registration.body(strings.Repeat("a", 129), registration.function),
			"control in ID":       registration.body(`a\u0007b`, registration.function),
			"uppercase function":  registration.body("upper", "Requests.collect"),
			"slash in function":   registration.body("slash", "requests/collect"),
			"colon in function":   registration.body("colon", "requests:collect"),
			"hyphen in function":  registration.body("hyphen", "requests-collect"),
			"underscore function": registration.body("underscore", "requests_collect"),
		}
		for name, body := range malformed {
			if _, refusal := respond(t, service, "a", registration.method, body); refusal == nil || refusal.Code != codeInvalidParams {
				t.Errorf("%s %s = %+v, want invalid params", registration.method, name, refusal)
			}
		}
		if _, refusal := respond(t, service, "a", registration.method, registration.body(strings.Repeat("a", 128), registration.function)); refusal != nil {
			t.Errorf("%s with a 128-byte ID: %+v", registration.method, refusal)
		}
	}
}
