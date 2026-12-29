package workbench

import (
	"context"
	"encoding/json"
	"runtime"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
)

// readyTerminal is a terminal provider that emits ready when it starts.
type readyTerminal struct {
	*testTerminal
	emit  func(json.RawMessage) nativeplugin.TerminalStatus
	ready string
}

func (t readyTerminal) Start(json.RawMessage) error {
	if status := t.emit(json.RawMessage(t.ready)); status != nativeplugin.TerminalOK {
		return &nativeplugin.TerminalCallError{Operation: "emit", Status: status}
	}
	return nil
}

func (t readyTerminal) Mount() (termview.Terminal, error) { return readyMounted{t}, nil }

// readyMounted is a readyTerminal once its load was mounted.
type readyMounted struct{ readyTerminal }

func (readyMounted) Mount() error { return nil }

func openReadyTerminal(ready string) termview.OpenTerminal {
	return func(_ context.Context, o termview.OpenOptions) (termview.Load, error) {
		return readyTerminal{&testTerminal{stream: o.Stream, wake: o.Wake, features: testTerminalFeatures}, o.Emit, ready}, nil
	}
}

// A program sees the terminal its provider says it is, and Lithe when the provider does not
// say. What the terminal's caller sets wins, and the version of the terminal Lithe itself was
// started from never shows.
func TestProgramsSeeTheTerminalTheProviderSaysItIs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses /bin/sh")
	}
	t.Setenv("TERM_PROGRAM", "Outer")
	t.Setenv("TERM_PROGRAM_VERSION", "outer-version")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.version = "9.8.7"
	h.open(t.TempDir())
	p := h.app.project
	for _, test := range []struct {
		name, ready string
		env, unset  []string
		want        string
	}{
		{name: "named", ready: `{"event":"ready","program":"test-term","programVersion":"4.5"}`, want: "[test-term][4.5]"},
		{name: "named without a version", ready: `{"event":"ready","program":"test-term"}`, want: "[test-term][]"},
		{name: "unnamed", ready: `{"event":"ready"}`, want: "[Lithe][9.8.7]"},
		{name: "not a name", ready: `{"event":"ready","program":"a\nB=1","programVersion":"4.5"}`, want: "[Lithe][9.8.7]"},
		{name: "set by the caller", ready: `{"event":"ready","program":"test-term"}`, env: []string{"TERM_PROGRAM=caller"}, want: "[caller][]"},
		{name: "removed by the caller", ready: `{"event":"ready","program":"test-term"}`, unset: []string{"TERM_PROGRAM"}, want: "[][]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h.app.openTerminal = openReadyTerminal(test.ready)
			term := h.app.newTerminalWith(p, terminalOptions{
				shell: "/bin/sh", args: []string{"-c", `echo "[$TERM_PROGRAM][$TERM_PROGRAM_VERSION]"; cat`},
				env: test.env, unset: test.unset, dir: p.root, activate: true,
			})
			if term == nil {
				t.Fatal("the terminal was not opened")
			}
			defer h.app.closeTerminal(p, term.id)
			term.view.Start()
			h.awaitTerminal(term, test.want)
		})
	}
}
