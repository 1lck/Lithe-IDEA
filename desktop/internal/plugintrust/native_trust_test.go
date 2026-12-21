package plugintrust

import (
	"os"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

const (
	testDigestA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testDigestB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// forgetLoaded drops the process memory of one preferences directory, as a restart does.
func forgetLoaded(t *testing.T, preferences *store.Store) {
	t.Helper()
	nativeTrust.Lock()
	defer nativeTrust.Unlock()
	delete(nativeTrust.loaded, preferences.Dir())
}

func TestNativeTrustSurvivesRestartUntilRevoked(t *testing.T) {
	preferences := store.At(t.TempDir())
	t.Cleanup(func() { forgetLoaded(t, preferences) })
	trust := NewNativeTrust(preferences)
	if _, loaded := trust.Known("dev.lithe.test.panel"); loaded {
		t.Fatal("memory claimed a file nobody read")
	}
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestA); err != nil || ok {
		t.Fatalf("fresh preferences trusted a plugin: %v", err)
	}
	if ok, loaded := trust.Known("dev.lithe.test.panel"); !loaded || ok {
		t.Fatal("reading the missing file did not settle memory as untrusted")
	}
	if err := trust.Trust("dev.lithe.test.panel", testDigestA); err != nil {
		t.Fatal(err)
	}
	if ok, _ := NewNativeTrust(preferences).Known("dev.lithe.test.panel"); !ok {
		t.Fatal("another window did not see the grant")
	}
	if ok, _ := trust.Known("dev.lithe.test.other"); ok {
		t.Fatal("trust leaked to another plugin")
	}

	forgetLoaded(t, preferences)
	if ok, err := NewNativeTrust(preferences).Trusted("dev.lithe.test.panel", testDigestA); err != nil || !ok {
		t.Fatalf("grant lost across restart: %v", err)
	}
	if err := trust.Revoke("dev.lithe.test.panel"); err != nil {
		t.Fatal(err)
	}
	if err := trust.Revoke("dev.lithe.test.panel"); err != nil {
		t.Fatalf("second revoke: %v", err)
	}
	forgetLoaded(t, preferences)
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestA); err != nil || ok {
		t.Fatalf("revoked grant survived restart: %v", err)
	}
}

// A grant is bound to the exact package digest: a changed or updated package
// keeps the plugin present but no longer trusted, and re-trusting replaces it.
func TestNativeTrustBindsToPackageDigest(t *testing.T) {
	preferences := store.At(t.TempDir())
	t.Cleanup(func() { forgetLoaded(t, preferences) })
	trust := NewNativeTrust(preferences)
	if err := trust.Trust("dev.lithe.test.panel", testDigestA); err != nil {
		t.Fatal(err)
	}
	forgetLoaded(t, preferences)
	trust = NewNativeTrust(preferences)
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestA); err != nil || !ok {
		t.Fatalf("trusted digest not honoured: %v", err)
	}
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestB); err != nil || ok {
		t.Fatalf("a different package digest was trusted: %v", err)
	}
	if ok, err := trust.Trusted("dev.lithe.test.panel", ""); err != nil || ok {
		t.Fatalf("an empty digest was trusted: %v", err)
	}
	if ok, err := trust.Present("dev.lithe.test.panel"); err != nil || !ok {
		t.Fatalf("a changed package dropped the remembered grant: %v", err)
	}
	if err := trust.Trust("dev.lithe.test.panel", testDigestB); err != nil {
		t.Fatal(err)
	}
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestA); err != nil || ok {
		t.Fatalf("re-trust kept the superseded digest: %v", err)
	}
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestB); err != nil || !ok {
		t.Fatalf("re-trust did not honour the new digest: %v", err)
	}
}

func TestNativeTrustAllListsRememberedPlugins(t *testing.T) {
	preferences := store.At(t.TempDir())
	t.Cleanup(func() { forgetLoaded(t, preferences) })
	trust := NewNativeTrust(preferences)
	if ids, err := trust.All(); err != nil || len(ids) != 0 {
		t.Fatalf("fresh preferences listed %v: %v", ids, err)
	}
	if err := trust.Trust("dev.lithe.test.b", testDigestA); err != nil {
		t.Fatal(err)
	}
	if err := trust.Trust("dev.lithe.test.a", testDigestB); err != nil {
		t.Fatal(err)
	}
	forgetLoaded(t, preferences)
	ids, err := NewNativeTrust(preferences).All()
	if err != nil || !slices.Equal(ids, []string{"dev.lithe.test.a", "dev.lithe.test.b"}) {
		t.Fatalf("All = %v, %v", ids, err)
	}
	if err := trust.Revoke("dev.lithe.test.a"); err != nil {
		t.Fatal(err)
	}
	if ids, err := trust.All(); err != nil || !slices.Equal(ids, []string{"dev.lithe.test.b"}) {
		t.Fatalf("All after revoke = %v, %v", ids, err)
	}
}

func TestNativeTrustUnreadableFileTrustsNothing(t *testing.T) {
	preferences := store.At(t.TempDir())
	t.Cleanup(func() { forgetLoaded(t, preferences) })
	if err := os.WriteFile(preferences.Path(nativeTrustFile), []byte(`{"plugins":"dev.lithe.test.panel"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	trust := NewNativeTrust(preferences)
	if ok, err := trust.Trusted("dev.lithe.test.panel", testDigestA); err == nil || ok {
		t.Fatalf("malformed trust file was accepted: %v", err)
	}
	if _, loaded := trust.Known("dev.lithe.test.panel"); loaded {
		t.Fatal("a failed read was cached as an answer")
	}
	if err := trust.Trust("dev.lithe.test.panel", testDigestA); err == nil {
		t.Fatal("a grant overwrote a file it could not read")
	}
}
