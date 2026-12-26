package agentchat

import (
	"context"
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

func TestAgentToolMissingIsOnlyAMissingInstallation(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&toolchain.UnavailableError{Tool: "cli", Code: "toolchain.unavailable"}, true},
		{fmt.Errorf("start: %w", &toolchain.UnavailableError{Tool: "cli"}), true},
		{&toolchain.UnavailableError{Terminal: true, Tool: "cli"}, false},
		{&core.Error{Command: "agents.start", Details: "agents.toolNotFound"}, true},
		{&core.Error{Command: "agents.start", Details: "agents.launchFailed"}, false},
		{context.DeadlineExceeded, false},
	}
	for _, c := range cases {
		if got := ToolMissing(c.err); got != c.want {
			t.Errorf("ToolMissing(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestAMissingAgentCLILeadsToItsPluginInPlugins(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	agent := conversation.agent
	h.app.finishConversationStart(h.app.project(), agent, "", 0, false, false, fmt.Errorf("resolve: %w", &toolchain.UnavailableError{Tool: agent.Tool, Code: "toolchain.notFound"}))
	if len(h.window.notices) == 0 {
		t.Fatal("a missing CLI was not reported")
	}
	entry := h.window.notices[0]
	want := i18n.SharedFormat(i18n.English, "desktop.agents.cliMissing", map[string]string{"agent": agent.DisplayName})
	if entry.Title != want || entry.Action != i18n.Shared(i18n.English, "desktop.agents.cliOpenPlugins") || entry.Act == nil {
		t.Fatalf("notification = %q with %q, want %q with the Plugins action", entry.Title, entry.Action, want)
	}
	if entry.Detail != i18n.Shared(i18n.English, "desktop.agents.cliMissingDetail") {
		t.Fatalf("notification detail = %q, want the explanation of the Plugins action", entry.Detail)
	}

	h.app.finishConversationStart(h.app.project(), agent, "", 0, false, false, &toolchain.UnavailableError{Terminal: true, Tool: agent.Tool, Code: "toolchain.pinnedUnavailable"})
	if entry := h.window.notices[0]; entry.Act != nil || entry.Title == want {
		t.Fatalf("a refused pinned CLI was reported as missing: %q", entry.Title)
	}
}
