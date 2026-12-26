package termview

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// readyPeer is a provider that emits ready from start, as lithe_native_terminal.h asks.
type readyPeer struct {
	*peer
	ready string
}

func (p readyPeer) Start(plan json.RawMessage) error {
	if p.Emit(json.RawMessage(p.ready)) != nativeplugin.TerminalOK {
		return nativeplugin.ErrTerminalBusy
	}
	return p.peer.Start(plan)
}

func openReady(ready string) func(context.Context, OpenOptions) (Terminal, error) {
	return func(_ context.Context, o OpenOptions) (Terminal, error) { return readyPeer{newPeer(o), ready}, nil }
}

func programEnv(p Program) []string { return []string{p.Name + "/" + p.Version} }

// The environment of a process is asked for after the provider said which terminal it is, for
// a local shell and a remote one, and each start asks the provider it runs in.
func TestTheProviderNamesItsTerminalBeforeTheProcessStarts(t *testing.T) {
	var started localshell.Config
	shell := &fakeShell{done: make(chan struct{})}
	view := newFakeView(shell, Config{Shell: "/bin/zsh", Env: programEnv}, &started)
	t.Cleanup(func() { view.Close() })
	view.open = openReady(`{"event":"ready","program":"first","programVersion":"1.2.0-dev+a_b"}`)
	view.Start()
	if len(started.Env) != 1 || started.Env[0] != "first/1.2.0-dev+a_b" {
		t.Fatalf("the shell started with %q", started.Env)
	}
	close(shell.done)
	view.Pump()
	shell.done = make(chan struct{})
	view.open = openReady(`{"event":"ready"}`)
	if !view.Restart() || len(started.Env) != 1 || started.Env[0] != "/" {
		t.Fatalf("a provider without a name inherited the last one's: %q", started.Env)
	}

	var remote []string
	host := testView(Config{Env: programEnv, OpenStream: func(_ context.Context, _, _ int, env []string, _ func()) (Stream, error) {
		remote = env
		return &fakeShell{done: make(chan struct{})}, nil
	}})
	t.Cleanup(func() { host.Close() })
	host.open = openReady(`{"event":"ready","program":"second","programVersion":"2"}`)
	host.Start()
	if len(remote) != 1 || remote[0] != "second/2" {
		t.Fatalf("the host's shell started with %q", remote)
	}
}

// What a provider declares reaches an environment, so only plain names do.
func TestAProgramIsAPlainName(t *testing.T) {
	long := strings.Repeat("a", maxProgramText)
	for _, test := range []struct {
		name, version string
		want          Program
	}{
		{"iTerm.app", "3.5.0", Program{"iTerm.app", "3.5.0"}},
		{"Apple_Terminal", "", Program{Name: "Apple_Terminal"}},
		{long, long, Program{long, long}},
		{long + "a", "1", Program{}},
		{"name", long + "a", Program{Name: "name"}},
		{"", "1", Program{}},
		{"two words", "1", Program{}},
		{"a\nB=1", "1", Program{}},
		{"a\x00", "1", Program{}},
		{"终端", "1", Program{}},
		{"name", "1\x1b[0m", Program{Name: "name"}},
	} {
		if got := declaredProgram(test.name, test.version); got != test.want {
			t.Errorf("declaredProgram(%q, %q) = %+v, want %+v", test.name, test.version, got, test.want)
		}
	}
}
