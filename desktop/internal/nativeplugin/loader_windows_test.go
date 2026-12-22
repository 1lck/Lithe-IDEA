package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// Mapping a real image needs no compiler: system libraries are valid DLLs that
// merely lack the plugin entry point. Windows keeps a mapped file, which must not
// fail this load or block the next library.
func TestMappedSnapshotDoesNotBlockLaterLoads(t *testing.T) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	// The mapped snapshots outlive the test, so t.TempDir could not remove them.
	before := Stats()
	for _, name := range []string{"version.dll", "winmm.dll"} {
		data, err := os.ReadFile(filepath.Join(system, name))
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(t.Context(), options(t, dir, name)); !errors.Is(err, ErrEntry) {
			t.Fatalf("%s: %v, want only a missing entry point", name, err)
		}
	}
	after := Stats()
	if after.CleanupFailures != before.CleanupFailures || after.Retained-before.Retained != 2 || after.Mappings-before.Mappings != 2 {
		t.Fatalf("%+v -> %+v", before, after)
	}
}
