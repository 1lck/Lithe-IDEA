package workbench

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/1lck/Lithe-IDEA/desktop/internal/termview"
	"github.com/vivaui/viva/gfx"
)

// testTerminal stands in for an installed native terminal provider in tests
// that have no package to install. It speaks only the host callbacks: it reads
// the shell's output from the stream and answers snapshots and copies from
// what it read.
type testTerminal struct {
	stream   *nativeplugin.TerminalStream
	wake     func()
	features nativeplugin.TerminalFeatures
	mu       sync.Mutex
	text     []byte
	closed   bool
}

const testTerminalFeatures = nativeplugin.TerminalInteractive | nativeplugin.TerminalHiddenStart |
	nativeplugin.TerminalRetainedText | nativeplugin.TerminalCopy | nativeplugin.TerminalFind | nativeplugin.TerminalClear

func testTerminalOpen(ctx context.Context, o termview.OpenOptions) (termview.Load, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if o.Stream == nil || o.Wake == nil {
		return nil, termview.ErrNoProvider
	}
	return &testTerminalLoad{t: &testTerminal{stream: o.Stream, wake: o.Wake, features: testTerminalFeatures}}, nil
}

type testTerminalLoad struct{ t *testTerminal }

func (l *testTerminalLoad) Mount() (termview.Terminal, error) { return l.t, nil }
func (l *testTerminalLoad) Close() error                      { return nil }

func (t *testTerminal) Mount() error                                 { return nil }
func (t *testTerminal) Viewport(nativeplugin.TerminalViewport) error { return nil }
func (t *testTerminal) View() error                                  { return nil }
func (t *testTerminal) Configure(json.RawMessage) error              { return nil }
func (t *testTerminal) Caret() (gfx.Rect, error)                     { return gfx.Rect{}, nil }
func (t *testTerminal) Features() nativeplugin.TerminalFeatures      { return t.features }
func (t *testTerminal) Prefill(text string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = append(t.text, text...)
	return nil
}
func (t *testTerminal) Find() error { return nil }
func (t *testTerminal) Clear() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text = nil
	return nil
}

func (t *testTerminal) Start(json.RawMessage) error { return nil }

// Pump drains what the transport has for this turn, as a provider's worker
// would, and asks for another frame when the display changed.
func (t *testTerminal) Pump(uint32, uint32) error {
	buf := make([]byte, 32*1024)
	grew := false
	for i := 0; i < 256; i++ {
		t.mu.Lock()
		closed := t.closed
		t.mu.Unlock()
		if closed {
			return nil
		}
		n, status := t.stream.Read(buf)
		if n > 0 {
			t.mu.Lock()
			t.text = append(t.text, buf[:n]...)
			t.mu.Unlock()
			grew = true
			continue
		}
		if status != nativeplugin.TerminalOK {
			break
		}
	}
	if grew && t.wake != nil {
		t.wake()
	}
	return nil
}

func (t *testTerminal) Snapshot(budget int) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := string(t.text)
	if budget > 0 && len(text) > budget {
		text = text[len(text)-budget:]
	}
	return text, nil
}

// Copy exports a selection only; the test terminal has none, so all-copy
// comes from the host's frozen snapshot.
func (t *testTerminal) Copy(int) (string, error) { return "", nil }

func (t *testTerminal) BeginClose(uint32) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	return nil
}

func (t *testTerminal) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	return nil
}
