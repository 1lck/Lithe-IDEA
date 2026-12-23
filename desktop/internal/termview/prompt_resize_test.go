package termview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
)

func configuredPromptToken(t *testing.T, p *peer) string {
	t.Helper()
	var c struct{ Behavior struct{ PromptToken string } }
	if len(p.configs) == 0 || json.Unmarshal(p.configs[len(p.configs)-1], &c) != nil {
		t.Fatal("missing terminal configuration")
	}
	return c.Behavior.PromptToken
}

func TestPromptTokenOnlyReachesTheMatchingProviderAtMount(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{})}
	view := newFakeView(shell, Config{Shell: "/bin/zsh", Dir: "/private-dir", Env: func(Program) []string { return []string{"PRIVATE=hidden"} }}, &started)
	t.Cleanup(func() { view.Close() })
	p := newPeer(OpenOptions{})
	view.open = openPeer(p)
	view.Start()
	first := started.PromptToken
	if first == "" || configuredPromptToken(t, p) != first {
		t.Fatal("provider and shell did not receive the same initial prompt token")
	}
	for _, private := range []string{started.Shell, started.Dir, "PRIVATE", "hidden"} {
		if strings.Contains(string(p.configs[0]), private) {
			t.Fatal("shell launch details reached the renderer")
		}
	}
	view.SetLook(Look{Dark: true})
	if err := view.Hide(); err != nil {
		t.Fatal(err)
	}
	if len(p.configs) != 2 || strings.Contains(string(p.configs[1]), first) {
		t.Fatal("appearance refresh repeated the launch token")
	}
	close(shell.done)
	view.Pump()
	shell.done = make(chan struct{})
	next := newPeer(OpenOptions{})
	view.open = openPeer(next)
	if !view.Restart() || started.PromptToken == "" || first == started.PromptToken || configuredPromptToken(t, next) != started.PromptToken {
		t.Fatal("restart did not bind a fresh prompt token to the new provider")
	}
}

func TestNoPromptTokenForUnintegratedStreams(t *testing.T) {
	for name, config := range map[string]Config{
		"plain":  {Shell: "/bin/zsh"},
		"args":   {Shell: "/bin/bash", Args: []string{}},
		"cmd":    {Shell: "cmd.exe"},
		"login":  {Shell: "bash.exe"},
		"raw":    {RawCommandLine: "echo test"},
		"legacy": {Open: func(int, int) (Shell, error) { return &fakeShell{done: make(chan struct{})}, nil }},
		"remote": {OpenStream: func(context.Context, int, int, []string, func()) (Stream, error) {
			return &fakeShell{done: make(chan struct{})}, nil
		}},
	} {
		t.Run(name, func(t *testing.T) {
			view, p := configuredView(config)
			t.Cleanup(func() { view.Close() })
			view.SetOptions(Options{PlainShell: name == "plain"})
			view.Start()
			if !view.running || configuredPromptToken(t, p) != "" || strings.Contains(string(p.configs[0]), "promptToken") {
				t.Fatal("expected a running provider without shell integration metadata")
			}
		})
	}
}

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
		t.Fatal("unexpected token format or shell arguments")
	}

	close(shell.done)
	view.Pump()
	shell.done = make(chan struct{})
	if !view.restart() {
		t.Fatal("the ended shell did not restart")
	}
	second := started.PromptToken
	if !valid(second) || second == first {
		t.Fatal("invalid or reused token after restart")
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
			t.Error("explicit arguments unexpectedly enabled prompt reporting")
		}
	}
}
