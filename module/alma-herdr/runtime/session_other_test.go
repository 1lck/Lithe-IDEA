//go:build !unix

package runtime

import (
	"context"
	"errors"
	"testing"

	"alma-herdr/core"
	"alma-herdr/pty"
)

func TestUnsupportedTerminalLeavesNoSession(t *testing.T) {
	for _, agent := range []core.AgentKind{core.AgentClaude, core.AgentCodex} {
		t.Run(string(agent), func(t *testing.T) {
			home := t.TempDir()
			b := fakeBackend(t, home)
			_, err := b.CreateSession(context.Background(), core.LaunchSpec{Agent: agent, Cwd: home, InitialPrompt: "first message"})
			if !errors.Is(err, pty.ErrUnsupported) {
				t.Fatalf("CreateSession = %v, want an unsupported terminal", err)
			}
			if got := len(b.Sessions()); got != 0 {
				t.Fatalf("%d sessions after a failed launch", got)
			}
		})
	}
}
