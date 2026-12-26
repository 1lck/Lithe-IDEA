package credentials

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type memoryBackend struct {
	items   map[string]string
	setFail error
	// deleteFail is returned by Delete from the deleteAt-th call on, as a secret store that
	// starts refusing part way through a cleanup; deleteAt 0 refuses the first one. The calls
	// before it stayed deleted.
	deleteFail error
	deleteAt   int
	deletes    int
}

func (m *memoryBackend) Get(service, account string) (string, error) {
	if v, ok := m.items[service+"|"+account]; ok {
		return v, nil
	}
	return "", ErrNotFound
}

func (m *memoryBackend) Set(service, account, secret string) error {
	if m.setFail != nil {
		return m.setFail
	}
	m.items[service+"|"+account] = secret
	return nil
}

func (m *memoryBackend) Delete(service, account string) error {
	if m.deleteFail != nil {
		m.deletes++
		if m.deleteAt <= 1 || m.deletes >= m.deleteAt {
			return m.deleteFail
		}
	}
	if _, ok := m.items[service+"|"+account]; !ok {
		return ErrNotFound
	}
	delete(m.items, service+"|"+account)
	return nil
}

func TestPluginsAreIsolatedByService(t *testing.T) {
	backend := &memoryBackend{items: map[string]string{}}
	store := New(backend)
	ctx := context.Background()
	if err := store.Set(ctx, "a.plugin", "token", "one"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, "b.plugin", "token"); ok {
		t.Fatal("another plugin read the secret")
	}
	if v, ok, err := store.Get(ctx, "a.plugin", "token"); err != nil || !ok || v != "one" {
		t.Fatalf("Get = %q %v %v", v, ok, err)
	}
	if _, ok := backend.items[ServicePrefix+".a.plugin|token"]; !ok {
		t.Fatalf("unexpected service names: %v", backend.items)
	}
}

// The Viva client is a separate product: reading or deleting a plugin's secret never
// reads, copies or removes what an older client stored, which that client still uses.
func TestGetAndDeleteLeaveTheOlderClientsItemsAlone(t *testing.T) {
	backend := &memoryBackend{items: map[string]string{}}
	const oldItem = "app.lithe.desktop.plugin-credentials.p|k"
	backend.items[oldItem] = "old"
	store := New(backend)
	ctx := context.Background()
	if v, ok, err := store.Get(ctx, "p", "k"); err != nil || ok || v != "" {
		t.Fatalf("Get = %q %v %v, want no current credential", v, ok, err)
	}
	if err := store.Delete(ctx, "p", "k"); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, "p", "missing"); err != nil {
		t.Fatalf("deleting a missing credential: %v", err)
	}
	if len(backend.items) != 1 || backend.items[oldItem] != "old" {
		t.Fatal("the older client's credential was changed or copied")
	}
}

func TestValidation(t *testing.T) {
	store := New(&memoryBackend{items: map[string]string{}})
	ctx := context.Background()
	for _, key := range []string{"", "has space", "sl/ash", strings.Repeat("a", 129)} {
		if err := store.Set(ctx, "p", key, "x"); !errors.Is(err, ErrInvalid) {
			t.Errorf("key %q: %v", key, err)
		}
	}
	if err := store.Set(ctx, "p", "k", strings.Repeat("a", MaxSecretBytes+1)); !errors.Is(err, ErrInvalid) {
		t.Errorf("oversize secret: %v", err)
	}
	if err := store.Set(ctx, "", "k", "x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty plugin: %v", err)
	}
}

func TestCancelledContextDoesNotWaitForTheBackend(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	store := New(blockingBackend{block})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := store.Get(ctx, "p", "k"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Get = %v", err)
	}
}

type blockingBackend struct{ block chan struct{} }

func (b blockingBackend) Get(string, string) (string, error) { <-b.block; return "", ErrNotFound }
func (b blockingBackend) Set(string, string, string) error   { <-b.block; return nil }
func (b blockingBackend) Delete(string, string) error        { <-b.block; return nil }

// TestPlatformStoreRoundTrip talks to the real secret store under a throwaway
// plugin ID. It is opt-in because an unsigned test binary can make the macOS
// Keychain ask for the user's password.
func TestPlatformStoreRoundTrip(t *testing.T) {
	if os.Getenv("LITHE_TEST_KEYCHAIN") != "1" {
		t.Skip("set LITHE_TEST_KEYCHAIN=1 to use the real platform secret store")
	}
	store := New(platformBackend())
	ctx := context.Background()
	const plugin = "lithe.test.credentials.roundtrip"
	t.Cleanup(func() { _ = store.Delete(ctx, plugin, "k") })
	if err := store.Set(ctx, plugin, "k", "secret-value"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := store.Get(ctx, plugin, "k"); err != nil || !ok || v != "secret-value" {
		t.Fatalf("Get = %q %v %v", v, ok, err)
	}
	if err := store.Delete(ctx, plugin, "k"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(ctx, plugin, "k"); ok {
		t.Fatal("still present after delete")
	}
}
