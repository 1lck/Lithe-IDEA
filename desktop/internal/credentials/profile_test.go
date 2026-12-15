package credentials

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/sandboxprofile"
)

// The preview's store is the profile's, so signing out in a preview leaves the token the
// installed application keeps where it is, and a fresh profile starts with no sign-in.
func TestProfileStoreIsolatesPreviewCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	installation := profileDirectoryOf(t, t.TempDir())
	preview := profileDirectoryOf(t, t.TempDir())

	// The installed application keeps a sign-in in the store of the installation.
	t.Setenv(sandboxprofile.EnvironmentVariable, installation)
	installed := Default()
	if err := installed.Set(ctx, "github", "access-token", "installed-token"); err != nil {
		t.Fatal(err)
	}

	// The preview signs in and out again in a profile of its own.
	t.Setenv(sandboxprofile.EnvironmentVariable, preview)
	sandboxed := Default()
	if _, ok, err := sandboxed.Get(ctx, "github", "access-token"); err != nil || ok {
		t.Fatalf("a fresh preview profile found a sign-in: %v %v", ok, err)
	}
	if err := sandboxed.Set(ctx, "github", "access-token", "preview-token"); err != nil {
		t.Fatal(err)
	}
	if err := sandboxed.Delete(ctx, "github", "access-token"); err != nil {
		t.Fatal(err)
	}

	// Signing out in the preview did not touch the installation's token.
	t.Setenv(sandboxprofile.EnvironmentVariable, installation)
	secret, ok, err := Default().Get(ctx, "github", "access-token")
	if err != nil || !ok || secret != "installed-token" {
		t.Fatalf("installation sign-in after the preview signed out: %q %v %v", secret, ok, err)
	}
}

// A preview that keeps its profile (make sandbox keep=1) keeps its own sign-in with it, and the
// secret is an owner-only file inside the profile rather than anything of the machine's.
func TestProfileStoreKeepsSecretsInsideTheProfile(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	directory := profileDirectoryOf(t, t.TempDir())
	t.Setenv(sandboxprofile.EnvironmentVariable, directory)
	store := Default()
	if err := store.Set(ctx, "github", "access-token", "preview-token"); err != nil {
		t.Fatal(err)
	}
	secret, ok, err := store.Get(ctx, "github", "access-token")
	if err != nil || !ok || secret != "preview-token" {
		t.Fatalf("kept sign-in: %q %v %v", secret, ok, err)
	}
	entries, err := os.ReadDir(profileDirectory())
	if err != nil || len(entries) == 0 {
		t.Fatalf("profile secrets: %v %v", entries, err)
	}
	for _, entry := range entries {
		file := filepath.Join(profileDirectory(), entry.Name())
		if filepath.Dir(file) != profileDirectory() {
			t.Fatalf("secret written outside the profile: %s", file)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("%s is %v, not owner-only", entry.Name(), info.Mode().Perm())
		}
	}
}

// A preview imports nothing from an older client: the store it gets has no legacy source that
// would read the machine's keychain.
func TestProfileStoreHasNoLegacySource(t *testing.T) {
	t.Setenv(sandboxprofile.EnvironmentVariable, t.TempDir())
	if Default().CanImport() {
		t.Fatal("a preview store offered to import another client's secrets")
	}
}

// profileDirectoryOf names the profile a store would use; the profile directory itself is the
// sandbox home, of which the credentials are one directory.
func profileDirectoryOf(t *testing.T, home string) string {
	t.Helper()
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return home
}
