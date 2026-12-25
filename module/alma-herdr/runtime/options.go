// Package runtime implements core.Backend by uniting 5-agent transcript
// discovery/tailing (alma-herdr/transcript), terminal prompt/status/suggestion
// parsing and safe confirm-before-send (alma-herdr/prompt), and local PTY
// process management (alma-herdr/pty).
package runtime

import (
	"context"
	"time"

	"alma-herdr/core"
	"alma-herdr/hc"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

// DriverFactory constructs a pty.Driver for CreateSession. When nil, LiveBackend
// launches a real local Unix PTY via pty.Start.
type DriverFactory func(ctx context.Context, id string, spec core.LaunchSpec) (pty.Driver, error)

// DefaultSettleDelay is the SettleDelay used for real CLIs.
const DefaultSettleDelay = 700 * time.Millisecond

// Config tunes LiveBackend discovery, polling, and PTY launching.
type Config struct {
	// Core enables persistent terminals instead of local PTYs.
	Core hc.Dialer

	// Registry supplies the 5-agent transcript parsers and discovery logic.
	// Defaults to transcript.DefaultRegistry().
	Registry *transcript.Registry

	// DiscoverOptions controls where transcript discovery scans for sessions.
	DiscoverOptions transcript.DiscoverOptions

	// Project is the folder of the editor project this backend works for. The
	// terminals it starts are marked with it, and it takes over only those when it
	// starts again: another window has the terminals of its own project. Empty
	// takes over every terminal.
	Project string

	// PollInterval sets how frequently Start() polls active PTY screens and
	// tails transcripts in the background. When <= 0, automatic background
	// polling is disabled, callers drive updates via PollOnce(), and work that
	// otherwise runs in the background (starting a CLI, typing a message) is done
	// before the call that caused it returns.
	PollInterval time.Duration

	// KeyGroupPause is the delay inserted between multi-step keystroke groups
	// (e.g. agy's alt+j -> 2 -> esc). Defaults to pty.DefaultKeyGroupPause
	// when < 0; 0 sends groups without sleeping (useful in headless tests).
	KeyGroupPause time.Duration

	// InitialPageLimit is the number of trailing transcript items loaded when
	// opening a discovered session. Defaults to 80.
	InitialPageLimit int

	// DiscoveryLimit caps how many discovered sessions are opened on disk.
	// Defaults to 1000 (0 means default).
	DiscoveryLimit int

	// SettleDelay is how long a CLI this backend started must keep showing its
	// input box before the first message is typed into it. A CLI can draw the box
	// first and put a trust or hooks dialog over it a moment later. Defaults to
	// DefaultSettleDelay when < 0.
	SettleDelay time.Duration

	// DriverFactory optionally overrides live PTY creation (for tests/demos).
	DriverFactory DriverFactory
}

func (c Config) withDefaults() Config {
	if c.Registry == nil {
		c.Registry = transcript.DefaultRegistry()
	}
	if c.InitialPageLimit <= 0 {
		c.InitialPageLimit = 80
	}
	if c.DiscoveryLimit <= 0 {
		c.DiscoveryLimit = 1000
	}
	if c.KeyGroupPause < 0 {
		c.KeyGroupPause = pty.DefaultKeyGroupPause
	}
	if c.SettleDelay < 0 {
		c.SettleDelay = DefaultSettleDelay
	}
	if c.DriverFactory == nil {
		c.DriverFactory = func(ctx context.Context, id string, spec core.LaunchSpec) (pty.Driver, error) {
			return pty.Start(ctx, pty.LaunchConfigFromSpec(id, spec))
		}
	}
	return c
}
