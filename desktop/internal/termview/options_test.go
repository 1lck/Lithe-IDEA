package termview

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
)

// With the shell integration off the user's shell starts without a token, so nothing it prints
// counts as a prompt. The switch applies from the next start: the shell running keeps its own.
func TestPlainShellStartsTheUsersShellWithoutIntegration(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{})}
	view := newFakeView(shell, Config{Shell: "/bin/zsh"}, &started)
	t.Cleanup(func() { view.Close() })
	view.SetOptions(Options{PlainShell: true})
	view.ensureStarted()
	if started.PromptToken != "" {
		t.Fatalf("the plain shell started with token %q", started.PromptToken)
	}

	view.SetOptions(Options{})
	close(shell.done)
	view.Pump()
	shell.done = make(chan struct{})
	if !view.restart() {
		t.Fatal("the ended shell did not restart")
	}
	if started.PromptToken == "" {
		t.Fatal("the shell started after the integration came back on has no token")
	}
}
