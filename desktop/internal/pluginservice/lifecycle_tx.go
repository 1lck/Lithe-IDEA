package pluginservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const maxLifecycleLatestEntries = 4096

// NormalizeRoot returns the canonical plugin-root key used to match services
// across project tabs and native windows on the same host, resolving symlinks
// and Windows directory junctions along the nearest existing ancestor.
func NormalizeRoot(root string) string {
	if root == "" {
		return ""
	}
	clean := filepath.Clean(root)
	canonical := clean
	var tail []string
	for {
		resolved, err := toolchain.ResolveNativePath(canonical)
		if err == nil {
			canonical = resolved
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			canonical = clean
			tail = nil
			break
		}
		parent := filepath.Dir(canonical)
		if parent == canonical {
			canonical = clean
			tail = nil
			break
		}
		tail = append(tail, filepath.Base(canonical))
		canonical = parent
	}
	for i := len(tail) - 1; i >= 0; i-- {
		canonical = filepath.Join(canonical, tail[i])
	}
	canonical = filepath.Clean(canonical)
	if runtime.GOOS == "windows" {
		return strings.ToLower(canonical)
	}
	return canonical
}

// SameRoot reports whether two plugin root paths identify the same directory.
func SameRoot(a, b string) bool {
	return NormalizeRoot(a) == NormalizeRoot(b)
}

// NormalizedRoot returns the pre-normalized plugin-root key for s without
// performing disk syscalls when s was assembled by Open or OpenAnother.
func (s *Service) NormalizedRoot() string {
	if s == nil {
		return ""
	}
	if s.normalizedRoot != "" {
		return s.normalizedRoot
	}
	return NormalizeRoot(s.Root)
}

type lifecycleWaiter struct {
	ready     chan struct{}
	cancelled bool
}

type lifecycleLane struct {
	active  bool
	waiters []*lifecycleWaiter
}

// lifecycleCoordinator serializes install, enable, disable and uninstall
// mutations per (normalized plugin root, plugin ID) across every project tab
// and native window in the process, while letting unrelated plugins proceed
// concurrently. Each reservation receives a monotonically increasing generation
// so late UI callbacks from superseded transactions can tell they are stale.
var lifecycleCoordinator = struct {
	mu     sync.Mutex
	gen    uint64
	lanes  map[runtimePreparationKey]*lifecycleLane
	latest map[runtimePreparationKey]uint64
}{
	lanes:  make(map[runtimePreparationKey]*lifecycleLane),
	latest: make(map[runtimePreparationKey]uint64),
}

// LifecycleTicket reserves a FIFO turn and latest-generation token for one
// plugin lifecycle transaction on a normalized plugin root.
type LifecycleTicket struct {
	key        runtimePreparationKey
	generation uint64
	waiter     *lifecycleWaiter
	mu         sync.Mutex
	acquired   bool
	released   bool
}

// LifecycleObservation captures the generation assigned to a displaced plugin
// when another plugin turned it off, without holding a lane turn.
type LifecycleObservation struct {
	key        runtimePreparationKey
	generation uint64
}

// ObserveDisplaced bumps and captures the latest generation for a plugin that
// another plugin's activation displaced, invalidating any earlier enable or
// install callbacks for the displaced plugin and letting the displacer detect
// subsequent user actions on it.
func (s *Service) ObserveDisplaced(id string) LifecycleObservation {
	key := s.preparationKey(id)
	lifecycleCoordinator.mu.Lock()
	lifecycleCoordinator.gen++
	gen := lifecycleCoordinator.gen
	lifecycleCoordinator.latest[key] = gen
	trimLifecycleLatestLocked()
	lifecycleCoordinator.mu.Unlock()
	return LifecycleObservation{key: key, generation: gen}
}

// IsCurrent reports whether no newer lifecycle transaction or displacement has
// occurred for the observed plugin since this observation.
func (o LifecycleObservation) IsCurrent() bool {
	if o.generation == 0 {
		return true
	}
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	return lifecycleCoordinator.latest[o.key] == o.generation
}

// ReserveLifecycle synchronously claims the next FIFO turn and generation for
// plugin id under s.Root. Calling it on the UI thread before spawning background
// work preserves exact user action order across tabs and windows.
func (s *Service) ReserveLifecycle(id string) *LifecycleTicket {
	key := s.preparationKey(id)
	waiter := &lifecycleWaiter{ready: make(chan struct{})}
	lifecycleCoordinator.mu.Lock()
	lifecycleCoordinator.gen++
	gen := lifecycleCoordinator.gen
	lifecycleCoordinator.latest[key] = gen
	trimLifecycleLatestLocked()
	lane := lifecycleCoordinator.lanes[key]
	if lane == nil {
		lane = &lifecycleLane{}
		lifecycleCoordinator.lanes[key] = lane
	}
	if !lane.active {
		lane.active = true
		close(waiter.ready)
	} else {
		lane.waiters = append(lane.waiters, waiter)
	}
	lifecycleCoordinator.mu.Unlock()
	return &LifecycleTicket{
		key:        key,
		generation: gen,
		waiter:     waiter,
	}
}

// HasActiveLifecycle reports whether a lifecycle transaction for plugin id on
// s.Root is currently active or queued.
func (s *Service) HasActiveLifecycle(id string) bool {
	key := s.preparationKey(id)
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	lane := lifecycleCoordinator.lanes[key]
	return lane != nil && lane.active
}

// Acquire blocks until this ticket reaches the head of its plugin's lane or ctx
// ends. On cancellation before acquisition, the waiter is removed so later
// transactions are never blocked.
func (t *LifecycleTicket) Acquire(ctx context.Context) error {
	if t == nil {
		return nil
	}
	select {
	case <-t.waiter.ready:
		if err := ctx.Err(); err != nil {
			t.Release()
			return err
		}
		t.mu.Lock()
		t.acquired = true
		t.mu.Unlock()
		return nil
	case <-ctx.Done():
		lifecycleCoordinator.mu.Lock()
		wonTurn := false
		select {
		case <-t.waiter.ready:
			wonTurn = true
		default:
			t.waiter.cancelled = true
			if lane := lifecycleCoordinator.lanes[t.key]; lane != nil {
				for i, waiter := range lane.waiters {
					if waiter == t.waiter {
						lane.waiters = append(lane.waiters[:i], lane.waiters[i+1:]...)
						break
					}
				}
			}
		}
		lifecycleCoordinator.mu.Unlock()
		if wonTurn {
			t.Release()
		} else {
			t.mu.Lock()
			t.released = true
			t.mu.Unlock()
		}
		return ctx.Err()
	}
}

// Release hands the lane to the next non-cancelled waiter or marks the lane idle.
// It is idempotent and safe even if called before Acquire.
func (t *LifecycleTicket) Release() {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.released {
		t.mu.Unlock()
		return
	}
	wasAcquired := t.acquired
	t.released = true
	t.mu.Unlock()

	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	isOwner := wasAcquired
	if !isOwner {
		select {
		case <-t.waiter.ready:
			isOwner = true
		default:
			t.waiter.cancelled = true
			if lane := lifecycleCoordinator.lanes[t.key]; lane != nil {
				for i, waiter := range lane.waiters {
					if waiter == t.waiter {
						lane.waiters = append(lane.waiters[:i], lane.waiters[i+1:]...)
						break
					}
				}
			}
		}
	}
	if !isOwner {
		return
	}
	lane := lifecycleCoordinator.lanes[t.key]
	if lane == nil {
		return
	}
	advanced := false
	for len(lane.waiters) > 0 {
		next := lane.waiters[0]
		lane.waiters = lane.waiters[1:]
		if next.cancelled {
			continue
		}
		close(next.ready)
		advanced = true
		break
	}
	if !advanced {
		lane.active = false
		delete(lifecycleCoordinator.lanes, t.key)
	}
}

// IsCurrent reports whether no newer lifecycle transaction for the same
// (normalized root, plugin ID) has been reserved since this ticket.
func (t *LifecycleTicket) IsCurrent() bool {
	if t == nil {
		return false
	}
	lifecycleCoordinator.mu.Lock()
	defer lifecycleCoordinator.mu.Unlock()
	return lifecycleCoordinator.latest[t.key] == t.generation
}

func trimLifecycleLatestLocked() {
	for len(lifecycleCoordinator.latest) > maxLifecycleLatestEntries {
		var oldestKey runtimePreparationKey
		var oldestGen uint64
		found := false
		for key, gen := range lifecycleCoordinator.latest {
			if _, busy := lifecycleCoordinator.lanes[key]; busy {
				continue
			}
			if !found || gen < oldestGen {
				oldestKey, oldestGen, found = key, gen, true
			}
		}
		if !found {
			return
		}
		delete(lifecycleCoordinator.latest, oldestKey)
	}
}
