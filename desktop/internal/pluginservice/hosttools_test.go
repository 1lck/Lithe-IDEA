package pluginservice

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// The backend of the fixture requires the tool "interpreter" and starts it itself.
func TestToolsResolveAnswersForTheRequiredTools(t *testing.T) {
	h := newRunHarness(t)
	workspace, ok := h.service.Contexts.ByPath(h.root)
	if !ok {
		t.Fatal("the workspace has no context")
	}
	type asked struct{ plugin, root, tool string }
	var got asked
	answer, failed := ToolInstallation{}, error(nil)
	h.service.Tools = func(_ context.Context, plugin, root, tool string) (ToolInstallation, error) {
		got = asked{plugin, root, tool}
		return answer, failed
	}
	inWorkspace := `{"tool":"interpreter","context":{"contextID":"` + workspace.ContextID + `","generation":1}}`

	answer = ToolInstallation{Executable: "/opt/interpreter/bin/interpreter", Home: "/opt/interpreter", Version: "3.2.1", Environment: map[string]string{"INTERPRETER_HOME": "/opt/interpreter"}}
	result, refusal := respond(t, h.service, runFixturePlugin, "tools/resolve", inWorkspace)
	if refusal != nil {
		t.Fatalf("resolve: %+v", refusal)
	}
	var installation ToolInstallation
	if err := json.Unmarshal(result, &installation); err != nil || !reflect.DeepEqual(installation, answer) {
		t.Fatalf("resolve = %s (%v), want %+v", result, err, answer)
	}
	if want := (asked{runFixturePlugin, workspace.Path, "interpreter"}); got != want {
		t.Fatalf("asked for %+v, want %+v", got, want)
	}

	// Without a context the choices of this machine count, and what the installation lacks is
	// left out while the environment is always an object.
	answer = ToolInstallation{Executable: "/usr/bin/interpreter"}
	result, refusal = respond(t, h.service, runFixturePlugin, "tools/resolve", `{"tool":"interpreter"}`)
	if refusal != nil || string(result) != `{"executable":"/usr/bin/interpreter","environment":{}}` {
		t.Fatalf("resolve = %s, %+v", result, refusal)
	}
	if want := (asked{runFixturePlugin, "", "interpreter"}); got != want {
		t.Fatalf("asked for %+v, want %+v", got, want)
	}

	for _, refused := range []struct {
		name, params, code, details string
		failed                      error
	}{
		{"a tool the manifest does not list", `{"tool":"compiler"}`, "plugin.host.permissionDenied", "", nil},
		{"a closed context", `{"tool":"interpreter","context":{"contextID":"gone","generation":1}}`, "plugin.host.contextExpired", "", nil},
		{"a tool that is not installed", inWorkspace, "plugin.host.toolUnresolved", `{"reason":"notFound","tool":"interpreter"}`, &toolchain.UnavailableError{Tool: "interpreter"}},
		{"a chosen installation that is gone", inWorkspace, "plugin.host.toolUnresolved", `{"reason":"unusable","tool":"interpreter"}`, &toolchain.UnavailableError{Tool: "interpreter", Terminal: true}},
	} {
		got, answer, failed = asked{}, ToolInstallation{}, refused.failed
		_, refusal := respond(t, h.service, runFixturePlugin, "tools/resolve", refused.params)
		if refusal == nil || refusal.Code != refused.code || string(refusal.Details) != refused.details {
			t.Errorf("%s = %+v, want %s %s", refused.name, refusal, refused.code, refused.details)
		}
		if refused.failed == nil && got != (asked{}) {
			t.Errorf("%s was resolved: %+v", refused.name, got)
		}
	}

	h.service.Tools = nil
	if _, refusal = respond(t, h.service, runFixturePlugin, "tools/resolve", inWorkspace); refusal == nil || refusal.Code != "plugin.host.toolUnresolved" {
		t.Fatalf("a host without a resolver = %+v", refusal)
	}
	if refusal.Message != errNoToolResolver.Error() {
		t.Fatalf("message = %q", refusal.Message)
	}
}
