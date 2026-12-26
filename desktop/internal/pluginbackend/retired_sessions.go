package pluginbackend

import (
	"context"
	"errors"
	"os"
	"sync"
	"weak"
)

// RetiredSessions lets another window recover unconfirmed processes after the
// original workbench has gone away. It owns no services, callbacks into the UI,
// project contexts or log sinks. A successful disposal drops its record at once.
type RetiredSessions struct {
	mu      sync.Mutex
	runner  weak.Pointer[Runner]
	kernel  Kernel
	pending map[*sessionOwner]struct{}
	retired bool
	release func()
}

type sessionOwner struct {
	temporary string // only a private server directory, protected by gate
	plugin    string
	ready     chan struct{}
	id        string // published by closing ready, empty on failed start
	gate      chan struct{}
	disposed  bool // protected by gate
}

// Register before handing a launch to Core. A window can close while that
// call is running. No new handoff is allowed after Retire.
func (s *RetiredSessions) begin(plugin string) (*sessionOwner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retired {
		return nil, errors.New("pluginbackend: runner retired")
	}
	owner := &sessionOwner{plugin: plugin, ready: make(chan struct{}), gate: make(chan struct{}, 1)}
	if s.pending == nil {
		s.pending = make(map[*sessionOwner]struct{})
	}
	s.pending[owner] = struct{}{}
	return owner, nil
}

// Called under owner.gate after confirmation. If removal fails, retry
// only that directory, never another destroy of the same process.
func (s *RetiredSessions) cleanup(owner *sessionOwner) error {
	if owner.temporary != "" {
		if err := os.RemoveAll(owner.temporary); err != nil {
			return err
		}
		owner.temporary = ""
	}
	s.forget(owner)
	return nil
}

func (s *RetiredSessions) forget(owner *sessionOwner) {
	s.mu.Lock()
	delete(s.pending, owner)
	var release func()
	if len(s.pending) == 0 {
		release, s.release = s.release, nil
	}
	s.mu.Unlock()
	if release != nil {
		release()
	}
}

// Retire seals this window's runner. The caller releases its registration
// when the last launch fails or the last process is confirmed destroyed.
func (r *Runner) Retire(release func()) *RetiredSessions {
	if r == nil {
		release()
		return nil
	}
	s := r.sessions
	s.mu.Lock()
	if s.retired || len(s.pending) == 0 {
		s.retired = true
		s.mu.Unlock()
		release()
		return nil
	}
	s.retired = true
	s.release = release
	s.mu.Unlock()
	return s
}

// StopOrphans retries shutdown only when the window can no longer supply
// the normal provider, language or host owners. Use the original event gate
// while any event pump still has a reference to the runner. If it has been
// collected, forward the final facts through the caller without retaining it.
func (s *RetiredSessions) StopOrphans(ctx context.Context, plugin string, fallback LogFacts) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	var pending []*sessionOwner
	for owner := range s.pending {
		if owner.plugin == plugin {
			pending = append(pending, owner)
		}
	}
	s.mu.Unlock()
	runner := s.runner.Value()
	if runner == nil {
		runner = New(s.kernel, nil)
		runner.sessions = s
		runner.SetLogFacts(fallback)
	}
	var failures []error
	for _, owner := range pending {
		select {
		case <-ctx.Done():
			return errors.Join(append(failures, ctx.Err())...)
		case <-owner.ready:
		}
		if owner.id != "" {
			_, err := runner.stopAndDispose(ctx, Session{ID: owner.id, PluginID: plugin, owner: owner}, true)
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
