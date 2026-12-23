package termview

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
	"github.com/vivaui/viva/gfx"
)

// peer records calls, not terminal semantics. Tests use plain data, or
// inspect the exact binary transcript instead of emulating a screen.
type peer struct {
	OpenOptions
	features       nativeplugin.TerminalFeatures
	calls          []string
	views          []nativeplugin.TerminalViewport
	pumps          []uint32
	configs        []json.RawMessage
	input          []byte
	selection      string
	snapshotLimits []int
	fail           string
	refuse         error // what Configure answers
	caret          gfx.Rect
	chunk          int
	pause          bool
	closeBusy      bool
}

func newPeer(o OpenOptions) *peer {
	return &peer{OpenOptions: o, features: nativeplugin.TerminalHiddenStart | nativeplugin.TerminalInteractive | nativeplugin.TerminalFind | nativeplugin.TerminalClear | nativeplugin.TerminalCopy | nativeplugin.TerminalRetainedText}
}
func openPeer(p *peer) func(context.Context, OpenOptions) (Terminal, error) {
	return func(_ context.Context, o OpenOptions) (Terminal, error) { p.OpenOptions = o; return p, nil }
}
func testView(c Config) *View {
	v := New(c)
	v.open = func(_ context.Context, o OpenOptions) (Terminal, error) { return newPeer(o), nil }
	return v
}
func (p *peer) call(name string) error {
	p.calls = append(p.calls, name)
	if p.fail == name {
		return errors.New(name)
	}
	return nil
}
func (p *peer) Mount() error                            { return p.call("mount") }
func (p *peer) Features() nativeplugin.TerminalFeatures { return p.features }
func (p *peer) Start(plan json.RawMessage) error {
	if plan != nil {
		return errors.New("unexpected launch plan")
	}
	return p.call("start")
}
func (p *peer) Viewport(next nativeplugin.TerminalViewport) error {
	p.views = append(p.views, next)
	return p.call("viewport")
}
func (p *peer) View() error              { return p.call("view") }
func (p *peer) Caret() (gfx.Rect, error) { return p.caret, p.call("caret") }
func (p *peer) Configure(config json.RawMessage) error {
	p.configs = append(p.configs, slices.Clone(config))
	return errors.Join(p.refuse, p.call("configure"))
}
func (p *peer) Prefill(text string) error {
	p.input = append(p.input, text...)
	return p.call("prefill")
}
func (p *peer) Snapshot(n int) (string, error) {
	p.snapshotLimits = append(p.snapshotLimits, n)
	return tail(string(p.input), n), p.call("snapshot")
}
func (p *peer) Copy(int) (string, error) { return p.selection, p.call("copy") }
func (p *peer) Clear() error             { return p.call("clear") }
func (p *peer) Find() error              { return p.call("find") }
func (p *peer) BeginClose(uint32) error  { return p.call("begin") }
func (p *peer) Close() error {
	if p.closeBusy {
		p.closeBusy = false
		return nativeplugin.ErrTerminalBusy
	}
	return p.call("close")
}
func (p *peer) Pump(flags, budget uint32) error {
	if budget == 0 || flags == 0 {
		return errors.New("missing budget or readiness")
	}
	p.pumps = append(p.pumps, flags)
	if err := p.call("pump"); err != nil {
		return err
	}
	if p.pause || flags&nativeplugin.TerminalReadable == 0 {
		return nil
	}
	var buf [128]byte
	for {
		n, status := p.Stream.Read(buf[:min(max(1, p.chunk), len(buf))])
		if status == nativeplugin.TerminalEOF || status == nativeplugin.TerminalLater {
			return nil
		}
		if status != nativeplugin.TerminalOK || n == 0 {
			return errors.New("invalid read")
		}
		p.input = append(p.input, buf[:n]...)
		if p.chunk != 0 {
			return nil
		}
	}
}

func TestMountFailureNeverOpensTransportOrRetries(t *testing.T) {
	for _, op := range []string{"mount", "viewport", "prefill", "start", "features"} {
		t.Run(op, func(t *testing.T) {
			var p *peer
			var launches, errorsSeen int
			v := testView(Config{Prefill: "history", Open: func(int, int) (Stream, error) { launches++; return nil, nil }, Started: func(pid int, err error) {
				if err != nil && pid == 0 {
					errorsSeen++
				}
			}})
			v.open = func(_ context.Context, o OpenOptions) (Terminal, error) {
				p = newPeer(o)
				p.fail = op
				if op == "features" {
					p.features = 0
				}
				return p, nil
			}
			v.Start()
			v.Start()
			v.Pump()
			v.Close()
			if launches != 0 || errorsSeen != 1 || !slices.Contains(p.calls, "close") || slices.Index(p.calls, "close") != len(p.calls)-1 {
				t.Fatalf("launch=%d errors=%d calls=%v", launches, errorsSeen, p.calls)
			}
		})
	}
}
