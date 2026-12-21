//go:build windows && cgo

package nativeplugin

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// An image whose import table names another file can only be mapped by the OS
// loader, so this acceptance test builds real libraries with the toolchain the
// desktop already needs for cgo.
func compileDependencyPair(t testing.TB, root string) (Options, Dependency) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	run := func(cmd string, args ...string) string {
		t.Helper()
		c := exec.CommandContext(ctx, cmd, args...)
		c.WaitDelay = time.Second
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v: %s", cmd, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	cc := run("go", "env", "CC")
	entry, dependency := "dependency-entry"+libraryExt, "lithe-test-dependency"+libraryExt
	// -nostdlib keeps the images free of every import beyond the helper
	// library, so the outcome never depends on the CRT a machine deploys.
	run(cc, "-shared", "-nostdlib", "-o", filepath.Join(root, dependency), "testdata/dependency_helper.c")
	run(cc, "-shared", "-nostdlib", "-o", filepath.Join(root, entry), "testdata/dependency_entry.c",
		"-L"+root, "-l"+strings.TrimSuffix(dependency, libraryExt))
	data, err := os.ReadFile(filepath.Join(root, dependency))
	if err != nil {
		t.Fatal(err)
	}
	return options(t, root, entry), Dependency{Library: dependency, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}
}

func TestWindowsDeclaredDependency(t *testing.T) {
	packageDir := t.TempDir()
	// The mapped image outlives this test: Windows denies unlinking a file
	// with an image section, so the retained directory cannot be removed here
	// and t.TempDir would fail the test while cleaning it up. The loader stages
	// in the user cache, so this test owns that root for its duration.
	cache, err := os.MkdirTemp("", "lithe-native-acceptance-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(cache); err != nil {
			t.Logf("retained image directory left in the cache root: %s (%v)", cache, err)
		}
	})
	for _, key := range []string{"TMPDIR", "TMP", "TEMP", "LOCALAPPDATA"} {
		t.Setenv(key, cache)
	}
	staging := filepath.Join(cache, "Lithe", "native-snapshots")
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	o, dependency := compileDependencyPair(t, packageDir)

	// An import the manifest does not declare resolves from nowhere: not the
	// package, not the application directory and not PATH.
	if _, err := Open(t.Context(), o); !errors.Is(err, ErrLaunch) {
		t.Fatalf("undeclared dependency resolved: %v", err)
	}
	if files, err := os.ReadDir(staging); err != nil || len(files) != 0 {
		t.Fatalf("a failed load left images staged: %v, %v", files, err)
	}

	declared := o
	declared.Dependencies = []Dependency{dependency}
	before := Stats()
	s, err := Open(t.Context(), declared)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if !moduleLoaded(dependency.Library) {
		t.Fatal("the staged dependency is not mapped under its file name")
	}
	if after := Stats(); after.CleanupFailures != before.CleanupFailures {
		t.Fatalf("a mapped image failed to clean up: %+v -> %+v", before, after)
	}
	// The image section keeps the private directory alive, and the dependency
	// is staged there under the exact file name the entry library imports.
	kept, err := os.ReadDir(staging)
	if err != nil || len(kept) != 1 {
		t.Fatalf("retained image directories: %v, %v", kept, err)
	}
	staged, err := os.ReadDir(filepath.Join(staging, kept[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(staged))
	for _, entry := range staged {
		names = append(names, entry.Name())
	}
	if !slices.Contains(names, dependency.Library) {
		t.Fatalf("dependency %q not staged beside the image: %v", dependency.Library, names)
	}

	// A retained image must not lock the loader out of later loads.
	reopened, err := Open(t.Context(), declared)
	if err != nil {
		t.Fatalf("reopen of a retained image: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	// Package bytes that no longer match the approved digest never reuse the
	// resident image, even though it was verified from this same declaration.
	if err := os.WriteFile(filepath.Join(o.Package, dependency.Library), []byte("replaced after approval"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(t.Context(), declared); err == nil || !strings.Contains(err.Error(), "native dependency SHA-256 mismatch") {
		t.Fatalf("accepted unverified dependency bytes: %v", err)
	}
}
