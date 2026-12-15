package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Storage modes for Lithe's global AI provider keys.
const (
	// ProviderKeyStorageFile keeps provider API keys in an owner-only (0600) file under Lithe's
	// platform writable application data directory (the default).
	ProviderKeyStorageFile = "file"
	// ProviderKeyStorageKeychain keeps provider API keys in the platform secret store
	// (macOS Keychain, Windows Credential Manager, Linux Secret Service).
	ProviderKeyStorageKeychain = "keychain"
)

// ProviderKeysService is the platform secret-store service name for AI provider keys.
const ProviderKeysService = "app.lithe.viva.ai-provider-keys"

const providerKeysIndexAccount = "_index"

// NormalizeProviderKeyStorage maps empty or unknown persisted values to the default file mode.
func NormalizeProviderKeyStorage(mode string) string {
	switch mode {
	case ProviderKeyStorageKeychain:
		return ProviderKeyStorageKeychain
	default:
		return ProviderKeyStorageFile
	}
}

// ValidateProviderKeySecret reports whether secret can be kept as a provider API key. The
// platform secret stores cap what they hold, so the provider dialog checks every key the user
// typed before it writes anything: a key the store refuses would leave the provider saved
// without it.
func ValidateProviderKeySecret(secret string) error {
	if len(secret) == 0 || len(secret) > MaxSecretBytes {
		return fmt.Errorf("%w: secret", ErrInvalid)
	}
	return nil
}

// MaskKey masks an API key for display (for example "sk-u…aszY") without revealing the middle.
func MaskKey(secret string) string {
	runes := []rune(strings.TrimSpace(secret))
	n := len(runes)
	if n == 0 {
		return ""
	}
	if n <= 4 {
		return "••••"
	}
	if n < 10 {
		return string(runes[:2]) + "…" + string(runes[n-2:])
	}
	return string(runes[:4]) + "…" + string(runes[n-4:])
}

// ProviderKeyStore stores global AI provider API keys in either an owner-only file in Lithe's
// application data directory (default) or the platform keychain, and migrates every stored key
// cleanly when the user switches mode.
type ProviderKeyStore struct {
	mu       sync.Mutex
	filePath string
	backend  Backend
	mode     string
	staged   bool // Freeze edits until the settings writer settles this copy.
	editing  bool // A provider operation spans multiple key writes and possible rollback.
}

var errProviderKeysStaged = errors.New("provider key storage is switching; retry the edit when it finishes")

// NewProviderKeyStore creates a store backed by filePath (owner-only JSON) and backend (platform
// keychain; nil defaults to the platform store, which in a sandbox preview is the profile's own
// store, so a preview switched to keychain mode still touches no keychain of the machine).
func NewProviderKeyStore(filePath string, backend Backend, mode string) *ProviderKeyStore {
	if backend == nil {
		backend = platformStore()
	}
	return &ProviderKeyStore{
		filePath: filePath,
		backend:  backend,
		mode:     NormalizeProviderKeyStorage(mode),
	}
}

var errProviderKeysBusy = errors.New("provider keys are being edited; retry when the edit finishes")

// BeginEdit excludes migration from a multi-step provider save or removal without
// holding the store mutex across Core calls. Defer the returned release function.
func (s *ProviderKeyStore) BeginEdit() (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged {
		return nil, errProviderKeysStaged
	}
	if s.editing {
		return nil, errProviderKeysBusy
	}
	s.editing = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.editing = false
	}, nil
}

// Mode returns the currently active storage mode (ProviderKeyStorageFile or ProviderKeyStorageKeychain).
func (s *ProviderKeyStore) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

func providerAccountKey(providerID, accountID string) (string, error) {
	if err := validate(providerID, accountID); err != nil {
		return "", err
	}
	return providerID + "/" + accountID, nil
}

// Get reads the plaintext secret for (providerID, accountID) from the active storage backend.
func (s *ProviderKeyStore) Get(ctx context.Context, providerID, accountID string) (string, bool, error) {
	key, err := providerAccountKey(providerID, accountID)
	if err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode == ProviderKeyStorageKeychain {
		secret, err := run(ctx, func() (string, error) {
			return s.backend.Get(ProviderKeysService, key)
		})
		if errors.Is(err, ErrNotFound) {
			return "", false, nil
		}
		if err != nil {
			return "", false, err
		}
		return secret, true, nil
	}
	items, err := s.readFile()
	if err != nil {
		return "", false, err
	}
	secret, ok := items[key]
	return secret, ok, nil
}

// Set stores secret for (providerID, accountID) in the active storage backend.
func (s *ProviderKeyStore) Set(ctx context.Context, providerID, accountID, secret string) error {
	key, err := providerAccountKey(providerID, accountID)
	if err != nil {
		return err
	}
	if err := ValidateProviderKeySecret(secret); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged {
		return errProviderKeysStaged
	}
	if s.mode == ProviderKeyStorageKeychain {
		if err := s.setKeychain(ctx, key, secret); err != nil {
			return err
		}
		return s.addKeychainIndex(ctx, key)
	}
	items, err := s.readFile()
	if err != nil {
		return err
	}
	items[key] = secret
	return s.writeFile(items)
}

// Delete removes the secret for (providerID, accountID) from the active storage backend.
func (s *ProviderKeyStore) Delete(ctx context.Context, providerID, accountID string) error {
	key, err := providerAccountKey(providerID, accountID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged {
		return errProviderKeysStaged
	}
	if s.mode == ProviderKeyStorageKeychain {
		if err := s.deleteKeychain(ctx, key); err != nil {
			return err
		}
		return s.removeKeychainIndex(ctx, key)
	}
	items, err := s.readFile()
	if err != nil {
		return err
	}
	if _, ok := items[key]; !ok {
		return nil
	}
	delete(items, key)
	return s.writeFile(items)
}

// DeleteProvider removes every stored key belonging to providerID.
func (s *ProviderKeyStore) DeleteProvider(ctx context.Context, providerID string) error {
	if err := validate(providerID, "a"); err != nil {
		return err
	}
	prefix := providerID + "/"
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged {
		return errProviderKeysStaged
	}
	if s.mode == ProviderKeyStorageKeychain {
		keys, err := s.readKeychainIndex(ctx)
		if err != nil {
			return err
		}
		var kept []string
		for _, k := range keys {
			if strings.HasPrefix(k, prefix) {
				if err := s.deleteKeychain(ctx, k); err != nil {
					return err
				}
			} else {
				kept = append(kept, k)
			}
		}
		return s.writeKeychainIndex(ctx, kept)
	}
	items, err := s.readFile()
	if err != nil {
		return err
	}
	changed := false
	for k := range items {
		if strings.HasPrefix(k, prefix) {
			delete(items, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.writeFile(items)
}

// RenameProvider moves all stored keys of oldID under newID in the active backend.
func (s *ProviderKeyStore) RenameProvider(ctx context.Context, oldID, newID string) error {
	if oldID == newID {
		return nil
	}
	if err := validate(oldID, "a"); err != nil {
		return err
	}
	if err := validate(newID, "a"); err != nil {
		return err
	}
	oldPrefix := oldID + "/"
	newPrefix := newID + "/"
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.staged {
		return errProviderKeysStaged
	}
	if s.mode == ProviderKeyStorageKeychain {
		keys, err := s.readKeychainIndex(ctx)
		if err != nil {
			return err
		}
		type move struct{ oldKey, newKey, secret string }
		var moves []move
		var nextKeys []string
		for _, k := range keys {
			if strings.HasPrefix(k, oldPrefix) {
				secret, err := run(ctx, func() (string, error) {
					return s.backend.Get(ProviderKeysService, k)
				})
				if errors.Is(err, ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				nk := newPrefix + strings.TrimPrefix(k, oldPrefix)
				moves = append(moves, move{oldKey: k, newKey: nk, secret: secret})
				nextKeys = append(nextKeys, nk)
			} else {
				nextKeys = append(nextKeys, k)
			}
		}
		if len(moves) == 0 {
			return nil
		}
		for _, mv := range moves {
			if err := s.setKeychain(ctx, mv.newKey, mv.secret); err != nil {
				return err
			}
		}
		if err := s.writeKeychainIndex(ctx, nextKeys); err != nil {
			return err
		}
		for _, mv := range moves {
			if err := s.deleteKeychain(ctx, mv.oldKey); err != nil {
				return err
			}
		}
		return nil
	}
	items, err := s.readFile()
	if err != nil {
		return err
	}
	changed := false
	for k, v := range items {
		if strings.HasPrefix(k, oldPrefix) {
			nk := newPrefix + strings.TrimPrefix(k, oldPrefix)
			items[nk] = v
			delete(items, k)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.writeFile(items)
}

// providerKeysMigration is the durable record of a completed copy between the two storage
// modes: Target holds every key Source had, and Source may already be partly cleaned up. While
// it is there a retry finishes that cleanup instead of copying a source the cleanup emptied.
type providerKeysMigration struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

// Migrate moves every stored key from the current storage mode to targetMode: it copies them
// all first and removes them from the previous store only once the whole copy is written. An
// interrupted cleanup is finished by the next call, which reuses the completed copy instead of
// overwriting it with what is left of the previous store.
func (s *ProviderKeyStore) Migrate(ctx context.Context, targetMode string) error {
	if err := s.Stage(ctx, targetMode); err != nil {
		return err
	}
	return s.Complete(ctx, targetMode)
}

// Stage copies every stored key to targetMode and records that the copy is complete, leaving
// the current store exactly as it was. A caller that keeps the chosen mode outside this store
// (Lithe's settings file) commits it first and then calls Complete, so an interruption before
// or during that commit leaves every key where the uncommitted mode still looks for it. Staging
// is idempotent: a retry of a switch whose copy completed reuses it.
func (s *ProviderKeyStore) Stage(ctx context.Context, targetMode string) error {
	target := NormalizeProviderKeyStorage(targetMode)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode == target {
		return nil
	}
	if s.staged {
		return nil
	}
	if s.editing {
		return errProviderKeysBusy
	}
	// A record from another process lifetime may predate edits to the source.
	// Settle it before taking a fresh snapshot.
	if err := s.resume(ctx); err != nil {
		return err
	}
	var err error
	if target == ProviderKeyStorageKeychain {
		err = s.copyFileToKeychain(ctx)
	} else {
		err = s.copyKeychainToFile(ctx)
	}
	if err != nil {
		return err
	}
	if err := s.writeMigration(providerKeysMigration{Source: s.mode, Target: target}); err != nil {
		return err
	}
	s.staged = true
	return nil
}

// Complete finishes a switch to targetMode whose keys Stage already copied: it removes what the
// previous store still holds and activates the new mode. Cleanup is resumable, so a call that
// stopped part way is continued by the next one.
func (s *ProviderKeyStore) Complete(ctx context.Context, targetMode string) error {
	target := NormalizeProviderKeyStorage(targetMode)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.mode == target {
		// The mode is already the target: only a cleanup an interruption left is still owed.
		return s.resume(ctx)
	}
	if !s.staged {
		return fmt.Errorf("%w: no complete copy of the provider keys in %s", ErrInvalid, target)
	}
	return s.finishSwitch(ctx, providerKeysMigration{Source: s.mode, Target: target})
}

// Discard drops the record of a copy whose mode never reached the settings file. The active
// store stayed authoritative, so the next Stage copies it again; the abandoned copy in the
// other store is invisible until a later Stage overwrites it.
func (s *ProviderKeyStore) Discard() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.staged {
		return nil
	}
	s.staged = false
	return s.clearMigration()
}

// Resume settles a switch an interruption left behind, once the active mode is known again: a
// copy made for that mode has its cleanup finished, and one made for the other mode is dropped
// because the active store, which cleanup never touched, is the only source of truth.
func (s *ProviderKeyStore) Resume(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resume(ctx)
}

func (s *ProviderKeyStore) resume(ctx context.Context) error {
	if s.staged {
		return nil
	}
	mark, pending, err := s.readMigration()
	if err != nil {
		return err
	}
	if !pending {
		return nil
	}
	if mark.Target != s.mode {
		return s.clearMigration()
	}
	return s.finishSwitch(ctx, mark)
}

// Settings already name the complete copy. Cleanup failure must never redirect
// reads or edits to a partially emptied source.
func (s *ProviderKeyStore) finishSwitch(ctx context.Context, mark providerKeysMigration) error {
	s.mode = mark.Target
	s.staged = false
	if mark.Source == ProviderKeyStorageKeychain {
		if err := s.clearKeychain(ctx); err != nil {
			return err
		}
	} else if err := os.Remove(s.filePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.clearMigration()
}

// copyKeychainToFile writes every key the keychain holds into Lithe's owner-only file. The file
// is replaced whole, so it holds exactly the keychain's keys and nothing an earlier store left.
func (s *ProviderKeyStore) copyKeychainToFile(ctx context.Context) error {
	keys, err := s.readKeychainIndex(ctx)
	if err != nil {
		return err
	}
	items := make(map[string]string, len(keys))
	for _, k := range keys {
		secret, err := run(ctx, func() (string, error) {
			return s.backend.Get(ProviderKeysService, k)
		})
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		items[k] = secret
	}
	return s.writeFile(items)
}

// copyFileToKeychain writes every key the owner-only file holds into the keychain and leaves the
// keychain holding exactly those keys, so entries an earlier store left cannot come back with
// the next switch.
func (s *ProviderKeyStore) copyFileToKeychain(ctx context.Context) error {
	items, err := s.readFile()
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	stale, err := s.readKeychainIndex(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := s.setKeychain(ctx, k, items[k]); err != nil {
			return err
		}
	}
	if err := s.writeKeychainIndex(ctx, keys); err != nil {
		return err
	}
	for _, k := range stale {
		if _, ok := items[k]; ok {
			continue
		}
		if err := s.deleteKeychain(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

// clearKeychain removes every key the keychain holds. A key the interrupted cleanup already
// removed is skipped, so the call continues where the previous one stopped.
func (s *ProviderKeyStore) clearKeychain(ctx context.Context) error {
	keys, err := s.readKeychainIndex(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := s.deleteKeychain(ctx, k); err != nil {
			return err
		}
	}
	return s.deleteKeychain(ctx, providerKeysIndexAccount)
}

func (s *ProviderKeyStore) setKeychain(ctx context.Context, account, secret string) error {
	_, err := run(ctx, func() (struct{}, error) {
		return struct{}{}, s.backend.Set(ProviderKeysService, account, secret)
	})
	return err
}

func (s *ProviderKeyStore) deleteKeychain(ctx context.Context, account string) error {
	_, err := run(ctx, func() (struct{}, error) {
		err := s.backend.Delete(ProviderKeysService, account)
		if errors.Is(err, ErrNotFound) {
			return struct{}{}, nil
		}
		return struct{}{}, err
	})
	return err
}

func (s *ProviderKeyStore) readKeychainIndex(ctx context.Context) ([]string, error) {
	raw, err := run(ctx, func() (string, error) {
		return s.backend.Get(ProviderKeysService, providerKeysIndexAccount)
	})
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	if err := json.Unmarshal([]byte(raw), &keys); err != nil {
		return nil, err
	}
	return keys, nil
}

func (s *ProviderKeyStore) writeKeychainIndex(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return s.deleteKeychain(ctx, providerKeysIndexAccount)
	}
	unique := make(map[string]struct{}, len(keys))
	sorted := make([]string, 0, len(keys))
	for _, k := range keys {
		if _, ok := unique[k]; !ok {
			unique[k] = struct{}{}
			sorted = append(sorted, k)
		}
	}
	sort.Strings(sorted)
	encoded, err := json.Marshal(sorted)
	if err != nil {
		return err
	}
	return s.setKeychain(ctx, providerKeysIndexAccount, string(encoded))
}

func (s *ProviderKeyStore) addKeychainIndex(ctx context.Context, key string) error {
	keys, err := s.readKeychainIndex(ctx)
	if err != nil {
		return err
	}
	for _, existing := range keys {
		if existing == key {
			return nil
		}
	}
	return s.writeKeychainIndex(ctx, append(keys, key))
}

func (s *ProviderKeyStore) removeKeychainIndex(ctx context.Context, key string) error {
	keys, err := s.readKeychainIndex(ctx)
	if err != nil {
		return err
	}
	next := make([]string, 0, len(keys))
	for _, existing := range keys {
		if existing != key {
			next = append(next, existing)
		}
	}
	return s.writeKeychainIndex(ctx, next)
}

type providerKeyFile struct {
	Version int               `json:"version"`
	Keys    map[string]string `json:"keys"`
}

func (s *ProviderKeyStore) readFile() (map[string]string, error) {
	data, err := os.ReadFile(s.filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc providerKeyFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Keys == nil {
		return map[string]string{}, nil
	}
	return doc.Keys, nil
}

func (s *ProviderKeyStore) writeFile(items map[string]string) error {
	doc := providerKeyFile{Version: 1, Keys: items}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.filePath, data)
}

// migrationPath is the file beside the keys that records a copy this store made for a mode the
// caller has not committed yet.
func (s *ProviderKeyStore) migrationPath() string { return s.filePath + ".migration" }

func (s *ProviderKeyStore) readMigration() (providerKeysMigration, bool, error) {
	data, err := os.ReadFile(s.migrationPath())
	if errors.Is(err, fs.ErrNotExist) {
		return providerKeysMigration{}, false, nil
	}
	if err != nil {
		return providerKeysMigration{}, false, err
	}
	var mark providerKeysMigration
	if err := json.Unmarshal(data, &mark); err != nil {
		return providerKeysMigration{}, false, err
	}
	if !isProviderKeyStorage(mark.Source) || !isProviderKeyStorage(mark.Target) || mark.Source == mark.Target {
		return providerKeysMigration{}, false, fmt.Errorf("%w: provider key migration record", ErrInvalid)
	}
	return mark, true, nil
}

func (s *ProviderKeyStore) writeMigration(mark providerKeysMigration) error {
	data, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.migrationPath(), data)
}

func (s *ProviderKeyStore) clearMigration() error {
	if err := os.Remove(s.migrationPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func isProviderKeyStorage(mode string) bool {
	return mode == ProviderKeyStorageFile || mode == ProviderKeyStorageKeychain
}

// writeFileAtomic replaces path with data through an owner-only temporary file in the same
// directory, so a reader never sees a half-written file.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ai-provider-keys-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			// log-exempt: 同一次失败已经记录过：临时文件写入失败后的收尾清理。
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		// log-exempt: 同一次失败已经记录过：权限设置失败时关闭临时句柄。
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		// log-exempt: 同一次失败已经记录过：写入失败时关闭临时句柄。
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
