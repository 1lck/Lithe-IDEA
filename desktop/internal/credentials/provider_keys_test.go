package credentials

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestMaskKey(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"abcd", "••••"},
		{"12345678", "12…78"},
		{"sk-u123456789aszY", "sk-u…aszY"},
	}
	for _, tc := range cases {
		if got := MaskKey(tc.in); got != tc.want {
			t.Errorf("MaskKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestProviderKeyStoreFileAndMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "ai-provider-keys.json")
	backend := &memoryBackend{items: map[string]string{}}

	store := NewProviderKeyStore(path, backend, ProviderKeyStorageFile)
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode = %q", store.Mode())
	}

	if err := store.Set(ctx, "relay", "primary", "sk-test-primary-1234"); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(ctx, "relay", "backup", "sk-test-backup-5678"); err != nil {
		t.Fatal(err)
	}
	got, ok, err := store.Get(ctx, "relay", "primary")
	if err != nil || !ok || got != "sk-test-primary-1234" {
		t.Fatalf("Get = (%q, %v, %v)", got, ok, err)
	}

	// Rename provider in file mode.
	if err := store.RenameProvider(ctx, "relay", "relay2"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get(ctx, "relay", "primary"); err != nil || ok {
		t.Fatalf("old provider key remained: ok=%v err=%v", ok, err)
	}
	if got, ok, err := store.Get(ctx, "relay2", "primary"); err != nil || !ok || got != "sk-test-primary-1234" {
		t.Fatalf("renamed key = (%q, %v, %v)", got, ok, err)
	}

	// Failure during file -> keychain migration rolls back keychain writes and keeps file mode.
	backend.setFail = errors.New("keychain locked")
	if err := store.Migrate(ctx, ProviderKeyStorageKeychain); err == nil {
		t.Fatal("expected migration error when keychain rejects writes")
	}
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode changed after failed migration: %q", store.Mode())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file removed after failed migration: %v", err)
	}
	backend.setFail = nil

	// Successful migration file -> keychain deletes file and moves all keys.
	if err := store.Migrate(ctx, ProviderKeyStorageKeychain); err != nil {
		t.Fatal(err)
	}
	if store.Mode() != ProviderKeyStorageKeychain {
		t.Fatalf("mode = %q", store.Mode())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected file removed after migration, stat err = %v", err)
	}
	for acct, want := range map[string]string{"primary": "sk-test-primary-1234", "backup": "sk-test-backup-5678"} {
		got, ok, err := store.Get(ctx, "relay2", acct)
		if err != nil || !ok || got != want {
			t.Fatalf("keychain Get(%q) = (%q, %v, %v)", acct, got, ok, err)
		}
	}

	// Rename & delete in keychain mode.
	if err := store.RenameProvider(ctx, "relay2", "relay3"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "relay3", "backup"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get(ctx, "relay3", "backup"); err != nil || ok {
		t.Fatalf("deleted keychain key remained: ok=%v err=%v", ok, err)
	}

	// Migrate keychain -> file restores file and clears keychain.
	if err := store.Migrate(ctx, ProviderKeyStorageFile); err != nil {
		t.Fatal(err)
	}
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode = %q", store.Mode())
	}
	if len(backend.items) != 0 {
		t.Fatalf("keychain not cleared after migrating back to file: %v", backend.items)
	}
	if got, ok, err := store.Get(ctx, "relay3", "primary"); err != nil || !ok || got != "sk-test-primary-1234" {
		t.Fatalf("restored file Get = (%q, %v, %v)", got, ok, err)
	}

	// DeleteProvider clears all remaining keys for relay3.
	if err := store.DeleteProvider(ctx, "relay3"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get(ctx, "relay3", "primary"); err != nil || ok {
		t.Fatalf("provider key remained after DeleteProvider: ok=%v err=%v", ok, err)
	}
}

// A keychain cleanup that stops after its first key must not send the retry back to the emptied
// keychain: the complete copy the first attempt wrote stays the source of every key.
func TestProviderKeyStoreMigrationFinishesAnInterruptedCleanup(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ai-provider-keys.json")
	backend := &memoryBackend{items: map[string]string{}}
	want := map[string]string{"primary": "sk-test-primary-1234", "backup": "sk-test-backup-5678"}

	store := NewProviderKeyStore(path, backend, ProviderKeyStorageKeychain)
	for acct, secret := range want {
		if err := store.Set(ctx, "relay", acct, secret); err != nil {
			t.Fatal(err)
		}
	}

	// The first key leaves the keychain, the second one does not: the copy in the file is
	// complete but the switch never finished.
	backend.deleteFail = errors.New("keychain locked")
	backend.deleteAt = 2
	if err := store.Migrate(ctx, ProviderKeyStorageFile); err == nil {
		t.Fatal("expected the interrupted keychain cleanup to report its error")
	}
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode after cleanup failure = %q, want file", store.Mode())
	}
	for acct, secret := range want {
		if got, ok, err := store.Get(ctx, "relay", acct); err != nil || !ok || got != secret {
			t.Fatalf("incomplete active copy for %s: %v", acct, err)
		}
	}
	want["primary"] = "edited-after-cleanup-failure"
	if err := store.Set(ctx, "relay", "primary", want["primary"]); err != nil {
		t.Fatal(err)
	}

	backend.deleteFail = nil
	if err := store.Migrate(ctx, ProviderKeyStorageFile); err != nil {
		t.Fatalf("retry of the interrupted migration: %v", err)
	}
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode = %q after the retry, want file", store.Mode())
	}
	for acct, secret := range want {
		got, ok, err := store.Get(ctx, "relay", acct)
		if err != nil || !ok || got != secret {
			t.Fatalf("Get(%q) after the retry = (%q, %v, %v), want %q", acct, got, ok, err, secret)
		}
	}
	if len(backend.items) != 0 {
		t.Fatalf("keychain still holds keys after the retry: %v", backend.items)
	}
}

// Keys copied for a mode the caller never committed stay in the previous store, and the record
// of that copy is dropped so the next switch copies the current keys again.
func TestProviderKeyStoreStagedSwitchKeepsTheSourceUntilCompleted(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ai-provider-keys.json")
	backend := &memoryBackend{items: map[string]string{}}

	store := NewProviderKeyStore(path, backend, ProviderKeyStorageFile)
	if err := store.Set(ctx, "relay", "primary", "sk-test-primary-1234"); err != nil {
		t.Fatal(err)
	}
	release, err := store.BeginEdit()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Stage(ctx, ProviderKeyStorageKeychain); !errors.Is(err, errProviderKeysBusy) {
		t.Fatalf("migration interrupted an edit: %v", err)
	}
	release()
	if err := store.Stage(ctx, ProviderKeyStorageKeychain); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BeginEdit(); !errors.Is(err, errProviderKeysStaged) {
		t.Fatalf("edit started during migration: %v", err)
	}
	if store.Mode() != ProviderKeyStorageFile {
		t.Fatalf("mode = %q after staging, want the store the mode still points at", store.Mode())
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("source file removed by Stage: %v", err)
	}
	if err := store.Resume(ctx); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"set":             store.Set(ctx, "relay", "primary", "pending-edit"),
		"delete":          store.Delete(ctx, "relay", "primary"),
		"delete provider": store.DeleteProvider(ctx, "relay"),
		"rename":          store.RenameProvider(ctx, "relay", "other"),
	} {
		if !errors.Is(err, errProviderKeysStaged) {
			t.Fatalf("%s during migration: %v", name, err)
		}
	}
	if err := store.Discard(); err != nil {
		t.Fatal(err)
	}

	// The abandoned copy holds a key the provider no longer has: the next switch must not
	// bring it back.
	if err := store.Delete(ctx, "relay", "primary"); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, ProviderKeyStorageKeychain); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := store.Get(ctx, "relay", "primary"); err != nil || ok {
		t.Fatalf("deleted key came back with the next switch: ok=%v err=%v", ok, err)
	}
}
