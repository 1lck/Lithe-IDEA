//go:build darwin

package nativeplugin

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// forgetStaged makes the next load find its files like a new run of Lithe does.
func forgetStaged(o Options) {
	stagedLibraries.Lock()
	defer stagedLibraries.Unlock()
	delete(stagedLibraries.names, imageKey(o))
}

func TestVerifiedCopyIsUsedAgainByTheNextRun(t *testing.T) {
	dir, staging := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", staging)
	library, helper := "kept"+libraryExt, "kept-helper"+libraryExt
	writeLibrary(t, dir, library, []byte("entry bytes"))
	o := options(t, dir, library)
	stage := func() string {
		t.Helper()
		forgetStaged(o)
		name, err := stageLibrary(t.Context(), o)
		checkTerminal(t, err)
		return name
	}
	first := stage()
	old := time.Now().Add(-snapshotStaleAge - time.Hour)
	checkTerminal(t, os.Chtimes(filepath.Dir(first), old, old))
	if again := stage(); again != first {
		t.Fatalf("a verified copy was made twice: %q, %q", first, again)
	}
	// Using a copy keeps it from being swept.
	checkTerminal(t, SweepSnapshots())
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("the copy in use was swept: %v", err)
	}

	// The same entry with a dependency is another set of files.
	plain := o
	o.Dependencies = []Dependency{{Library: helper, SHA256: writeLibrary(t, dir, helper, []byte("helper bytes"))}}
	paired := stage()
	if paired == first {
		t.Fatal("a copy without the declared dependency was used")
	}
	if again := stage(); again != paired {
		t.Fatalf("a verified set was copied twice: %q, %q", paired, again)
	}
	// Whatever happened to a copy since, only the approved bytes are loaded.
	checkTerminal(t, os.WriteFile(filepath.Join(filepath.Dir(paired), helper), []byte("other bytes!"), 0o600))
	if again := stage(); again == paired {
		t.Fatal("a copy with a changed dependency was used")
	}
	o = plain
	checkTerminal(t, os.WriteFile(filepath.Join(filepath.Dir(first), "extra"+libraryExt), []byte("x"), 0o600))
	second := stage()
	if second == first {
		t.Fatal("a copy beside an unknown library was used")
	}
	checkTerminal(t, os.Chmod(filepath.Dir(second), 0o755))
	if again := stage(); again == second {
		t.Fatal("a copy others can reach was used")
	}

	// The package is verified before any copy is looked for.
	checkTerminal(t, os.WriteFile(filepath.Join(dir, library), []byte("other bytes"), 0o600))
	forgetStaged(o)
	if name, err := stageLibrary(t.Context(), o); err == nil {
		t.Fatalf("a changed package loaded %q", name)
	}
}

func TestMappedLibraryLeavesItsCopyForTheNextRun(t *testing.T) {
	lockSettingsTest(t)
	t.Setenv("TMPDIR", t.TempDir())
	o := viewOptions(t, "-DTEST_NAME=keptcopy")
	o.Execution = Execution{Mode: InProcess}
	before := Stats()
	v, err := OpenView(t.Context(), o)
	checkTerminal(t, err)
	checkTerminal(t, v.Close())
	after := Stats()
	if after.Retained != before.Retained+1 || after.CleanupFailures != before.CleanupFailures {
		t.Fatalf("the mapped copy was not kept: %+v -> %+v", before, after)
	}
	forgetStaged(o)
	name, err := stageLibrary(t.Context(), o)
	checkTerminal(t, err)
	loadGate <- struct{}{}
	mapped := images[imageKey(o)].module.snapshot
	<-loadGate
	if filepath.Base(name) != mapped {
		t.Fatalf("the next run loads %q, this one mapped %q", filepath.Base(name), mapped)
	}
}
