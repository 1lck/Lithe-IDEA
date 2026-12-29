package plugintrust

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// nativeTrustFile lists the plugins the user allowed to run native views without
// asking each time, each pinned to the exact package digest they trusted. It is a
// consent, not an integrity check: every load still verifies the installed
// package, and a changed digest sends the user back to the consent dialog.
const nativeTrustFile = "plugin-native-trust.json"

type nativeTrustContents struct {
	SchemaVersion int               `json:"schemaVersion"`
	Plugins       map[string]string `json:"plugins"`
}

// Every window of a process opens its own NativeTrust over the same preferences,
// so the remembered set is process-wide and keyed by the preferences directory.
// A window drawing a view reads only this memory, never the file.
var nativeTrust = struct {
	sync.Mutex
	loaded map[string]map[string]string
}{loaded: make(map[string]map[string]string)}

// NativeTrust remembers which plugin packages may always run their native views.
type NativeTrust struct {
	preferences *store.Store
}

// NewNativeTrust returns the native trust kept with the client's preferences.
func NewNativeTrust(preferences *store.Store) *NativeTrust {
	return &NativeTrust{preferences: preferences}
}

// Known reports from memory only whether id has any remembered grant. loaded is
// false until a worker has read the file once in this process; the answer means
// nothing then. The grant's digest still decides on the worker.
func (n *NativeTrust) Known(id string) (known, loaded bool) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, loaded := nativeTrust.loaded[n.preferences.Dir()]
	_, known = ids[id]
	return known, loaded
}

// Present reports whether id has a remembered grant at any digest, reading the
// file on first use. A changed package keeps the id present but no longer Trusted.
func (n *NativeTrust) Present(id string) (bool, error) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return false, err
	}
	_, ok := ids[id]
	return ok, nil
}

// All lists the plugin IDs with a remembered grant, reading the file on first
// use. The digest each is bound to is not reported: a caller showing a revoke
// entry only needs to know a grant exists.
func (n *NativeTrust) All() ([]string, error) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}

// Trusted reports whether id is trusted at exactly this package digest, reading
// the file on first use.
func (n *NativeTrust) Trusted(id, digest string) (bool, error) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return false, err
	}
	stored, ok := ids[id]
	return ok && digest != "" && stored == digest, nil
}

// Trust records that id may always run its native views at this exact digest,
// replacing any digest remembered for an earlier package of the same plugin.
func (n *NativeTrust) Trust(id, digest string) error {
	return n.change(id, digest, true)
}

// Revoke forgets the grant in id. Revoking a plugin never trusted is not an error.
func (n *NativeTrust) Revoke(id string) error {
	return n.change(id, "", false)
}

func (n *NativeTrust) change(id, digest string, trusted bool) error {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return err
	}
	if stored, ok := ids[id]; ok == trusted && (!trusted || stored == digest) {
		return nil
	}
	next := maps.Clone(ids)
	if next == nil {
		next = make(map[string]string, 1)
	}
	if trusted {
		next[id] = digest
	} else {
		delete(next, id)
	}
	contents := nativeTrustContents{SchemaVersion: 1, Plugins: next}
	if err := n.preferences.Save(nativeTrustFile, contents); err != nil {
		return fmt.Errorf("write native plugin trust: %w", err)
	}
	nativeTrust.loaded[n.preferences.Dir()] = next
	return nil
}

// load runs under the mutex. The file is read once per process; later changes go
// through change, which keeps the memory and the file in step.
func (n *NativeTrust) load() (map[string]string, error) {
	dir := n.preferences.Dir()
	if ids, ok := nativeTrust.loaded[dir]; ok {
		return ids, nil
	}
	var contents nativeTrustContents
	if _, err := n.preferences.Load(nativeTrustFile, &contents); err != nil {
		return nil, fmt.Errorf("read native plugin trust: %w", err)
	}
	if err := n.preferences.Unread(nativeTrustFile); err != nil {
		return nil, fmt.Errorf("read native plugin trust: %w", err)
	}
	ids := make(map[string]string, len(contents.Plugins))
	for id, digest := range contents.Plugins {
		if id != "" && digest != "" {
			ids[id] = digest
		}
	}
	nativeTrust.loaded[dir] = ids
	return ids, nil
}
