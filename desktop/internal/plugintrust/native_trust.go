package plugintrust

import (
	"fmt"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// nativeTrustFile lists the plugins the user allowed to run native views without
// asking each time. It is a consent, not an integrity check: every load still
// verifies the installed package against its approval and the view's digest.
const nativeTrustFile = "plugin-native-trust.json"

type nativeTrustContents struct {
	SchemaVersion int      `json:"schemaVersion"`
	Plugins       []string `json:"plugins"`
}

// Every window of a process opens its own NativeTrust over the same preferences,
// so the remembered set is process-wide and keyed by the preferences directory.
// A window drawing a view reads only this memory, never the file.
var nativeTrust = struct {
	sync.Mutex
	loaded map[string]map[string]struct{}
}{loaded: make(map[string]map[string]struct{})}

// NativeTrust remembers which plugins may always run their native views.
type NativeTrust struct {
	preferences *store.Store
}

// NewNativeTrust returns the native trust kept with the client's preferences.
func NewNativeTrust(preferences *store.Store) *NativeTrust {
	return &NativeTrust{preferences: preferences}
}

// Known reports from memory only whether id is trusted. loaded is false until a
// worker has read the file once in this process; the answer means nothing then.
func (n *NativeTrust) Known(id string) (trusted, loaded bool) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, loaded := nativeTrust.loaded[n.preferences.Dir()]
	_, trusted = ids[id]
	return trusted, loaded
}

// Trusted reports whether id is trusted, reading the file on first use.
func (n *NativeTrust) Trusted(id string) (bool, error) {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return false, err
	}
	_, ok := ids[id]
	return ok, nil
}

// Trust records that id may always run its native views.
func (n *NativeTrust) Trust(id string) error {
	return n.change(id, true)
}

// Revoke forgets the trust in id. Revoking a plugin never trusted is not an error.
func (n *NativeTrust) Revoke(id string) error {
	return n.change(id, false)
}

func (n *NativeTrust) change(id string, trusted bool) error {
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	ids, err := n.load()
	if err != nil {
		return err
	}
	if _, ok := ids[id]; ok == trusted {
		return nil
	}
	next := make(map[string]struct{}, len(ids)+1)
	for other := range ids {
		next[other] = struct{}{}
	}
	if trusted {
		next[id] = struct{}{}
	} else {
		delete(next, id)
	}
	contents := nativeTrustContents{SchemaVersion: 1, Plugins: make([]string, 0, len(next))}
	for other := range next {
		contents.Plugins = append(contents.Plugins, other)
	}
	slices.Sort(contents.Plugins)
	if err := n.preferences.Save(nativeTrustFile, contents); err != nil {
		return fmt.Errorf("write native plugin trust: %w", err)
	}
	nativeTrust.loaded[n.preferences.Dir()] = next
	return nil
}

// load runs under the mutex. The file is read once per process; later changes go
// through change, which keeps the memory and the file in step.
func (n *NativeTrust) load() (map[string]struct{}, error) {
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
	ids := make(map[string]struct{}, len(contents.Plugins))
	for _, id := range contents.Plugins {
		ids[id] = struct{}{}
	}
	nativeTrust.loaded[dir] = ids
	return ids, nil
}
