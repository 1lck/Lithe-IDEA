package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// providerKeyStorageWindow opens a window over dir with the key store Lithe builds from the saved
// settings: keysPath is its file and backend is the secret store beside it, both of which outlive
// the window so a test can open a second one as a restart does.
func providerKeyStorageWindow(t *testing.T, dir string, backend credentials.Backend, keysPath string) (*harness, *credentials.ProviderKeyStore) {
	t.Helper()
	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: core.NewClient()},
		Store:     store.At(dir),
		Languages: []string{"zh-Hans"},
	})
	h.settle()
	keys := credentials.NewProviderKeyStore(keysPath, backend, h.app.settings.ProviderKeyStorage)
	h.app.providerKeys = keys
	return h, keys
}

// providerKeyStorageDir is a preference directory that already saved the given key storage mode.
func providerKeyStorageDir(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark","providerKeyStorage":"`+mode+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestProviderKeyStorageLateSaveWinsAfterWaiterCancellation(t *testing.T) {
	const source, target = credentials.ProviderKeyStorageFile, credentials.ProviderKeyStorageKeychain
	dir := providerKeyStorageDir(t, source)
	h, keys := providerKeyStorageWindow(t, dir, &memoryCredentialBackend{items: map[string]string{}}, filepath.Join(dir, "keys.json"))
	if err := keys.Set(t.Context(), "relay", "primary", "synthetic"); err != nil {
		t.Fatal(err)
	}
	if err := keys.Stage(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	batch := h.app.enqueueSettingsWithKeyMode(false, nil, target)
	h.app.saveSettings() // A stale snapshot must not undo the committed mode.
	mode, err := batch.finishKeySwitch(ctx, keys, source, target)
	h.settle()
	if err != nil || mode != target || keys.Mode() != target {
		t.Fatalf("late save: mode=%q active=%q err=%v", mode, keys.Mode(), err)
	}
	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found || saved.ProviderKeyStorage != target {
		t.Fatalf("late disk mode=%q err=%v", saved.ProviderKeyStorage, err)
	}
	if got, ok, err := keys.Get(t.Context(), "relay", "primary"); err != nil || !ok || got != "synthetic" {
		t.Fatalf("late save lost the staged key: %v", err)
	}
}

// Switching the key storage copies the keys and empties the previous store only after the mode
// is saved. A settings write that fails leaves the saved mode on the store that still holds
// every key, so a restart finds them all.
func TestProviderKeyStorageSwitchKeepsKeysWhenSettingsSaveFails(t *testing.T) {
	ctx := context.Background()
	dir := providerKeyStorageDir(t, settingswindow.ProviderKeyStorageFile)
	keysPath := filepath.Join(dir, "ai-provider-keys.json")
	backend := &memoryCredentialBackend{items: map[string]string{}}
	h, keys := providerKeyStorageWindow(t, dir, backend, keysPath)
	want := map[string]string{"primary": "sk-test-primary-1234", "backup": "sk-test-backup-5678"}
	for acct, secret := range want {
		if err := keys.Set(ctx, "relay", acct, secret); err != nil {
			t.Fatal(err)
		}
	}

	writeErr := errors.New("settings write failed")
	h.app.settingsDiskWriter = func(*store.Store, settings) (string, error) {
		return "", writeErr
	}
	h.app.setProviderKeyStorage(settingswindow.ProviderKeyStorageKeychain)
	h.settle()
	h.settle()

	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load saved settings: found=%v err=%v", found, err)
	}
	if got := settingswindow.NormalizeProviderKeyStorage(saved.ProviderKeyStorage); got != settingswindow.ProviderKeyStorageFile {
		t.Fatalf("saved storage mode = %q, want the mode the failed write left", got)
	}
	if keys.Mode() != credentials.ProviderKeyStorageFile {
		t.Fatalf("key store mode = %q, want the store the saved mode points at", keys.Mode())
	}
	state := agentSessionSettings{a: h.app}.State()
	if state.ProviderKeyStorage != settingswindow.ProviderKeyStorageFile {
		t.Fatalf("settings page shows %q, want the saved mode", state.ProviderKeyStorage)
	}
	if !strings.Contains(state.Error, writeErr.Error()) {
		t.Fatalf("settings page error = %q, want the settings write failure", state.Error)
	}

	// A restart opens the store the saved mode names, and every key is still in it.
	restarted, restartedKeys := providerKeyStorageWindow(t, dir, backend, keysPath)
	if got := restartedKeys.Mode(); got != settingswindow.ProviderKeyStorageFile {
		t.Fatalf("restarted key store mode = %q, want %q", got, settingswindow.ProviderKeyStorageFile)
	}
	if restarted.app.settings.ProviderKeyStorage != settingswindow.ProviderKeyStorageFile {
		t.Fatalf("restarted settings mode = %q, want %q", restarted.app.settings.ProviderKeyStorage, settingswindow.ProviderKeyStorageFile)
	}
	for acct, secret := range want {
		got, ok, err := restartedKeys.Get(ctx, "relay", acct)
		if err != nil || !ok || got != secret {
			t.Fatalf("key after restart (%q) = (%q, %v, %v), want %q", acct, got, ok, err, secret)
		}
	}
}

// A switch that completes moves every key to the chosen store and leaves nothing behind in the
// previous one, so a restart reads the keys from the keychain the saved mode now names.
func TestProviderKeyStorageSwitchMovesKeysAfterTheModeIsSaved(t *testing.T) {
	ctx := context.Background()
	dir := providerKeyStorageDir(t, settingswindow.ProviderKeyStorageFile)
	keysPath := filepath.Join(dir, "ai-provider-keys.json")
	backend := &memoryCredentialBackend{items: map[string]string{}}
	h, keys := providerKeyStorageWindow(t, dir, backend, keysPath)
	if err := keys.Set(ctx, "relay", "primary", "sk-test-primary-1234"); err != nil {
		t.Fatal(err)
	}

	h.app.setProviderKeyStorage(settingswindow.ProviderKeyStorageKeychain)
	h.settle()
	h.settle()

	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load saved settings: found=%v err=%v", found, err)
	}
	if saved.ProviderKeyStorage != settingswindow.ProviderKeyStorageKeychain {
		t.Fatalf("saved storage mode = %q, want %q", saved.ProviderKeyStorage, settingswindow.ProviderKeyStorageKeychain)
	}
	if keys.Mode() != credentials.ProviderKeyStorageKeychain {
		t.Fatalf("key store mode = %q, want %q", keys.Mode(), credentials.ProviderKeyStorageKeychain)
	}
	if _, err := os.Stat(keysPath); !os.IsNotExist(err) {
		t.Fatalf("key file still there after the switch: %v", err)
	}

	restarted, restartedKeys := providerKeyStorageWindow(t, dir, backend, keysPath)
	if got := restartedKeys.Mode(); got != settingswindow.ProviderKeyStorageKeychain {
		t.Fatalf("restarted key store mode = %q, want %q", got, settingswindow.ProviderKeyStorageKeychain)
	}
	if restarted.app.settings.ProviderKeyStorage != settingswindow.ProviderKeyStorageKeychain {
		t.Fatalf("restarted settings mode = %q, want %q", restarted.app.settings.ProviderKeyStorage, settingswindow.ProviderKeyStorageKeychain)
	}
	got, ok, err := restartedKeys.Get(ctx, "relay", "primary")
	if err != nil || !ok || got != "sk-test-primary-1234" {
		t.Fatalf("key in the restarted keychain store = (%q, %v, %v)", got, ok, err)
	}
}
