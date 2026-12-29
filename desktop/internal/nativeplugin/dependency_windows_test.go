//go:build windows && cgo

package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
)

func TestWindowsDeclaredDependency(t *testing.T) {
	// Compile in the package working directory. Only the installed process
	// maps DLLs, so the parent can clean its cache after the process exits.
	const packageEnv = "LITHE_TEST_NATIVE_DEPENDENCY_PACKAGE"
	if !installedpackagetest.InCopy() {
		pair := compileDependencyPair(t)
		t.Setenv(packageEnv, pair.Package)
	}
	if !installedpackagetest.Run(t) {
		return
	}
	packageDir := os.Getenv(packageEnv)
	o := options(t, packageDir, "process_view"+libraryExt)
	helper := options(t, packageDir, "process_dependency"+libraryExt)
	dependency := Dependency{Library: helper.Library, SHA256: helper.SHA256}
	roots, err := snapshotRoots()
	if err != nil {
		t.Fatal(err)
	}
	staging := roots[0]
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, staging)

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

// The child has its own loaded-module list. A declaration must not claim
// that its bytes supplied a name already occupied by a Windows module.
func TestWindowsDeclaredDependencyRejectsResidentModuleInChild(t *testing.T) {
	lockSettingsTest(t)
	o := compileDependencyPair(t)
	name := "kernel32.dll"
	bytes, err := os.ReadFile(filepath.Join(o.Package, o.Dependencies[0].Library))
	checkTerminal(t, err)
	o.Dependencies = append(o.Dependencies, Dependency{Library: name, SHA256: writeLibrary(t, o.Package, name, bytes)})
	o.Execution = isolated(t)
	t.Setenv("LOCALAPPDATA", t.TempDir())
	v, err := OpenView(t.Context(), o)
	if v != nil {
		checkTerminal(t, v.Close())
	}
	if !errors.Is(err, ErrLaunch) {
		t.Fatalf("resident dependency should be refused before the entry loads: %v", err)
	}
}
