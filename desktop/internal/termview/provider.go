package termview

import (
	"context"
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/nativeplugin"
)

// OpenOptions contains only the callbacks and minimum capabilities of this
// generation. The workbench supplies authority, policy and approval to the
// service separately. Never send a shell plan or environment to a renderer.
type OpenOptions struct {
	Stream           *nativeplugin.TerminalStream
	Wake             func()
	Emit             func(json.RawMessage) nativeplugin.TerminalStatus
	RequiredFeatures []string
}

// Load is satisfied by pluginservice.TerminalProviderLoad. Mount consumes
// the load on the UI thread. Close discards an abandoned, unmounted load.
type Load interface {
	Mount() (Terminal, error)
	Close() error
}
type OpenTerminal func(context.Context, OpenOptions) (Load, error)

// A service load must do its final generation check and mount exactly once.
// After transfer all calls (including repeated Close) go to the real terminal.
type binding struct {
	Terminal
	load Load
}

func (b *binding) Mount() error {
	t, err := b.load.Mount()
	if t != nil {
		b.Terminal = t
		b.load = nil
	}
	if t == nil && err == nil {
		return ErrNoProvider
	}
	return err
}
func (b *binding) Close() error {
	if b.load != nil {
		return b.load.Close()
	}
	return b.Terminal.Close()
}

func (s *endpoint) options(required nativeplugin.TerminalFeatures) OpenOptions {
	o := OpenOptions{Wake: s.wake, Emit: s.emit, Stream: &nativeplugin.TerminalStream{Read: s.read, Write: s.write, Resize: s.resize}}
	for _, f := range []struct {
		bit  nativeplugin.TerminalFeatures
		name string
	}{
		{nativeplugin.TerminalFind, "find"}, {nativeplugin.TerminalCopy, "copy"}, {nativeplugin.TerminalClear, "clear"},
		{nativeplugin.TerminalRetainedText, "retainedText"}, {nativeplugin.TerminalInteractive, "interactive"}, {nativeplugin.TerminalHiddenStart, "hiddenStart"},
	} {
		if required&f.bit != 0 {
			o.RequiredFeatures = append(o.RequiredFeatures, f.name)
		}
	}
	return o
}
