//go:build cgo

package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Make the loader resolve a genuine import. The entry refuses to mount unless
// the helper returned 42, so a successful OpenView proves the process called it.
func compileDependencyPair(t *testing.T) Options {
	t.Helper()
	root := t.TempDir()
	name := "process_dependency" + libraryExt
	var linker []string
	switch runtime.GOOS {
	case "darwin":
		linker = []string{"-Wl,-install_name,@loader_path/" + name}
	case "linux":
		linker = []string{"-Wl,-soname," + name}
	}
	helper := compileNative(t, root, "process_dependency", linker...)
	flags := []string{"-DTEST_DECLARED_DEPENDENCY", filepath.Join(root, helper.Library)}
	if runtime.GOOS == "linux" {
		flags = append(flags, "-Wl,-rpath,$ORIGIN")
	}
	o := compileNative(t, root, "process_view", flags...)
	o.Dependencies = []Dependency{{Library: helper.Library, SHA256: helper.SHA256}}
	return o
}

func TestViewProcessDeclaredDependency(t *testing.T) {
	lockSettingsTest(t)
	o := compileDependencyPair(t)
	o.Execution = isolated(t)
	cache := t.TempDir()
	t.Setenv("LOCALAPPDATA", cache)
	t.Setenv("TMPDIR", cache)
	stage := func(opts Options) string {
		t.Helper()
		entry, err := stageLibrary(t.Context(), opts)
		checkTerminal(t, err)
		return entry
	}
	startAndStop := func() {
		t.Helper()
		v, err := OpenView(t.Context(), o)
		checkTerminal(t, err)
		p, ok := v.(*viewProcess)
		if !ok {
			checkTerminal(t, v.Close())
			t.Fatalf("expected a child process, got %T", v)
		}
		done := p.link.dead
		checkTerminal(t, p.Close())
		waitClosed(t, "isolated view process exit", done)
	}
	// Prime the no-dependencies entry first. Reusing this file for a declared
	// dependency would leave the child without the library that it imports.
	bare := o
	bare.Dependencies = nil
	plain := stage(bare)
	first := stage(o)
	if first == plain {
		t.Fatal("an entry staged without dependencies was reused")
	}
	startAndStop()
	if again := stage(o); again != first {
		t.Fatalf("verified images were copied twice: %q, %q", first, again)
	}
	startAndStop()
	helper := o.Dependencies[0].Library
	// Replacing the source must fail even when the private copy is intact.
	source := filepath.Join(o.Package, helper)
	data, err := os.ReadFile(source)
	checkTerminal(t, err)
	changed := append([]byte(nil), data...)
	changed[len(changed)-1] ^= 1
	checkTerminal(t, os.WriteFile(source, changed, 0o600))
	if _, err := stageLibrary(t.Context(), o); err == nil {
		t.Fatal("changed package dependency bypassed verification on cache hit")
	}
	checkTerminal(t, os.WriteFile(source, data, 0o600))
	// A changed private copy must be replaced, never passed to the child.
	changeReleasedSnapshot(t, func() error { return os.WriteFile(filepath.Join(filepath.Dir(first), helper), changed, 0o600) })
	fresh := stage(o)
	if first == fresh {
		t.Fatal("staging reused a modified dependency")
	}
	startAndStop()
	// An extra file must not enter the DLL search directory on a cache hit.
	extra := filepath.Join(filepath.Dir(fresh), "extra"+libraryExt)
	checkTerminal(t, os.WriteFile(extra, data, 0o600))
	last := stage(o)
	if last == fresh {
		t.Fatal("staging reused a directory with an unlisted file")
	}
	checkTerminal(t, os.Remove(extra))
	// With all children gone, a sweep can delete the entry and every
	// dependency together. The next launch must restage the missing copy.
	sweep := func(name string) {
		t.Helper()
		dir := filepath.Dir(name)
		changeReleasedSnapshot(t, func() error { return sweepSnapshot(dir, time.Now().Add(time.Hour)) })
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("incomplete snapshot cleanup: %q, %v", dir, err)
		}
	}
	for _, name := range []string{plain, first, fresh, last} {
		sweep(name)
	}
	restart := stage(o)
	startAndStop()
	sweep(restart)
}
