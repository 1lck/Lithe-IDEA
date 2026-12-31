// Package buildprefs reads and updates the team's and user's build preference documents.
package buildprefs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/filelock"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	// TeamFile is relative to the workspace root.
	TeamFile = ".lithe/build/options.json"
	// LocalFile is stored in the app's data directory, keyed by workspace root.
	LocalFile = "build-local-options.json"
	// LocalLockFile coordinates read-modify-write updates to LocalFile across processes.
	LocalLockFile            = LocalFile + ".lock"
	buildOptionsMaximumBytes = 1 << 20
)

var (
	emptyTeam = json.RawMessage(`{"version":1,"systems":{}}`)
	// EmptyLocal is the default for a workspace without local preferences.
	EmptyLocal = json.RawMessage(`{"version":1,"document":{"version":1,"systems":{}}}`)
)

// LocalStore is the subset of *store.Store used to persist build-local-options.json.
// *store.Store implements it directly.
type LocalStore interface {
	Dir() string
	Path(name string) string
	Load(name string, value any) (bool, error)
	Save(name string, value any) error
}

func isNilStore(preferences LocalStore) bool {
	if preferences == nil {
		return true
	}
	concrete, ok := preferences.(*store.Store)
	return ok && concrete == nil
}

// Documents are passed to Core for validation and resolution.
type Documents struct {
	Team, Local json.RawMessage
}

type localLockEntry struct {
	sem  chan struct{}
	refs int
}

var localLocks struct {
	mu      sync.Mutex
	entries map[string]*localLockEntry
}

func readTeam(ctx context.Context, root string) (json.RawMessage, error) {
	snapshot, err := configfile.Capture(ctx, root, TeamFile, buildOptionsMaximumBytes)
	if err != nil {
		return nil, err
	}
	if !snapshot.Exists() {
		return emptyTeam, nil
	}
	team := snapshot.Bytes()
	if !json.Valid(team) {
		return nil, errors.New(TeamFile + ": invalid JSON")
	}
	return team, nil
}

func loadLocalMap(preferences LocalStore) (map[string]json.RawMessage, error) {
	all := map[string]json.RawMessage{}
	found, err := preferences.Load(LocalFile, &all)
	if err != nil {
		return nil, err
	}
	if found && all == nil {
		return nil, errors.New(LocalFile + ": invalid JSON")
	}
	if all == nil {
		all = map[string]json.RawMessage{}
	}
	return all, nil
}

func applyLocalEntry(all map[string]json.RawMessage, root string, local json.RawMessage) {
	if len(local) == 0 || slices.Equal(local, EmptyLocal) {
		delete(all, root)
		return
	}
	all[root] = local
}

// lockLocal serializes mutations to LocalFile for one store path across goroutines and windows in
// this process without polling, and across processes via filelock.Acquire.
func lockLocal(ctx context.Context, preferences LocalStore) (func() error, error) {
	lockPath := preferences.Path(LocalLockFile)
	if lockPath == "" {
		return nil, errors.New("build preferences lock path is empty")
	}
	key := filepath.Clean(lockPath)
	localLocks.mu.Lock()
	entry := localLocks.entries[key]
	if entry == nil {
		entry = &localLockEntry{sem: make(chan struct{}, 1)}
		if localLocks.entries == nil {
			localLocks.entries = map[string]*localLockEntry{}
		}
		localLocks.entries[key] = entry
	}
	entry.refs++
	localLocks.mu.Unlock()

	releaseInProcess := func(acquired bool) {
		if acquired {
			<-entry.sem
		}
		localLocks.mu.Lock()
		entry.refs--
		if entry.refs == 0 && localLocks.entries[key] == entry {
			delete(localLocks.entries, key)
		}
		localLocks.mu.Unlock()
	}

	if err := ctx.Err(); err != nil {
		releaseInProcess(false)
		return nil, err
	}
	select {
	case entry.sem <- struct{}{}:
	case <-ctx.Done():
		releaseInProcess(false)
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		releaseInProcess(true)
		return nil, err
	}

	if dir := preferences.Dir(); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			releaseInProcess(true)
			return nil, err
		}
	}
	releaseFile, err := filelock.Acquire(ctx, lockPath)
	if err != nil {
		releaseInProcess(true)
		return nil, err
	}

	var once sync.Once
	var unlockErr error
	return func() error {
		once.Do(func() {
			// Release the OS lock before waking the next in-process waiter so it never hits
			// filelock's 100ms retry sleep against our still-open handle.
			unlockErr = releaseFile()
			releaseInProcess(true)
		})
		return unlockErr
	}, nil
}

// Read reads the team document from the project and the local document from the data
// store. A document that exists but is not valid JSON is an error, not an empty document.
func Read(ctx context.Context, preferences LocalStore, root string) (Documents, error) {
	team, err := readTeam(ctx, root)
	return withLocal(ctx, preferences, root, team, err)
}

// ReadRemote uses the captured connection for the team document. The client
// root only identifies the entry in the user's local preference store.
func ReadRemote(ctx context.Context, preferences LocalStore, root string, readConfiguration func(context.Context, string, int64) (*string, error)) (Documents, error) {
	raw, err := readConfiguration(ctx, TeamFile, buildOptionsMaximumBytes)
	team := emptyTeam
	if err == nil && raw != nil {
		team = json.RawMessage(*raw)
		if !json.Valid(team) {
			err = errors.New(TeamFile + ": invalid JSON")
		}
	}
	return withLocal(ctx, preferences, root, team, err)
}

func withLocal(ctx context.Context, preferences LocalStore, root string, team json.RawMessage, err error) (Documents, error) {
	docs := Documents{Team: emptyTeam, Local: EmptyLocal}
	if err != nil {
		return docs, err
	}
	docs.Team = team
	if isNilStore(preferences) {
		return docs, nil
	}
	if err := ctx.Err(); err != nil {
		return docs, err
	}
	all, err := loadLocalMap(preferences)
	if err != nil {
		return docs, err
	}
	if local, ok := all[root]; ok && len(local) > 0 {
		docs.Local = local
	}
	return docs, nil
}

// UpdateLocal serializes the read-edit-save cycle for one workspace's entry in
// build-local-options.json across concurrent windows, projects, and processes.
// Corrupt team or local documents return an error without writing to disk.
func UpdateLocal(
	ctx context.Context,
	preferences LocalStore,
	root string,
	edit func(ctx context.Context, docs Documents) (local json.RawMessage, save bool, err error),
) (err error) {
	if isNilStore(preferences) {
		return errors.New("build preferences store is unavailable")
	}
	if edit == nil {
		return errors.New("build preferences update callback is nil")
	}
	unlock, err := lockLocal(ctx, preferences)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := unlock(); releaseErr != nil {
			err = errors.Join(err, releaseErr)
		}
	}()
	team, err := readTeam(ctx, root)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	all, err := loadLocalMap(preferences)
	if err != nil {
		return err
	}
	docs := Documents{Team: team, Local: EmptyLocal}
	if local, ok := all[root]; ok && len(local) > 0 {
		docs.Local = local
	}
	nextLocal, save, err := edit(ctx, docs)
	if err != nil || !save {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	applyLocalEntry(all, root, nextLocal)
	return preferences.Save(LocalFile, all)
}

// WriteLocal replaces root's entry in build-local-options.json under the same
// serialized lock as UpdateLocal, preserving corrupt files without overwriting them.
func WriteLocal(ctx context.Context, preferences LocalStore, root string, local json.RawMessage) (err error) {
	if isNilStore(preferences) {
		return errors.New("build preferences store is unavailable")
	}
	unlock, err := lockLocal(ctx, preferences)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := unlock(); releaseErr != nil {
			err = errors.Join(err, releaseErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	all, err := loadLocalMap(preferences)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	applyLocalEntry(all, root, local)
	return preferences.Save(LocalFile, all)
}
