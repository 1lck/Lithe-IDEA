package termview

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
)

// The user's shell reports its prompts under a token new to each start, without reusing an earlier token.
func TestTheUsersShellReportsItsPromptsUnderATokenNewToEachStart(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{})}
	view := newFakeView(shell, Config{Shell: "/bin/zsh"}, &started)
	t.Cleanup(func() { view.Close() })
	view.ensureStarted()
	first := started.PromptToken
	// The shell integration takes letters, digits, '-' and '_', at most 128 of them.
	valid := func(token string) bool {
		return token != "" && len(token) <= 128 && strings.Trim(token, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
	}
	if !valid(first) || started.Args != nil {
		t.Fatalf("the user's shell started with token %q and arguments %q", first, started.Args)
	}

	close(shell.done)
	view.Pump()
	shell.done = make(chan struct{})
	if !view.restart() {
		t.Fatal("the ended shell did not restart")
	}
	second := started.PromptToken
	if !valid(second) || second == first {
		t.Fatalf("the restarted shell has token %q after %q", second, first)
	}
}

// A program started with arguments of its own, which includes a shell the platform starts
// with some, is left as it is: it gets no token, so nothing it prints is taken for a prompt.
func TestAProgramWithArgumentsOfItsOwnGetsNoToken(t *testing.T) {
	for _, config := range []Config{
		{Shell: "tool", Args: []string{}},
		{Shell: "/bin/bash", Args: []string{"-c", "true"}},
		{Shell: `C:\Program Files\Git\bin\bash.exe`},
	} {
		var started localshell.Config
		view := newFakeView(&fakeShell{done: make(chan struct{})}, config, &started)
		view.ensureStarted()
		view.Close()
		if started.PromptToken != "" {
			t.Errorf("%s %q started with token %q", config.Shell, started.Args, started.PromptToken)
		}
	}
}
