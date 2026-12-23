package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"golang.org/x/sys/windows"
)

// Mapping a real image needs no compiler: system libraries are valid DLLs that
// merely lack the plugin entry point. Windows keeps a mapped file, which must not
// fail this load or block the next library.
func TestMappedSnapshotDoesNotBlockLaterLoads(t *testing.T) {
	// The parent owns the isolated cache and can remove the images after the
	// installed copy exits, even if an assertion fails while a DLL is mapped.
	if !installedpackagetest.Run(t) {
		return
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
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
	roots, err := snapshotRoots()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(roots[0])
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected two mapped snapshots: %v, %v", entries, err)
	}
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, entry := range entries {
		dir := filepath.Join(roots[0], entry.Name())
		installedpackagetest.Outside(t, dir)
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
		if err := sweepSnapshot(dir, old.Add(snapshotStaleAge)); err == nil {
			t.Fatal("expected Windows to refuse deletion of a mapped DLL")
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 2 || !isSnapshot(files[0]) || files[1].Name() != files[0].Name()+snapshotMarker {
			t.Fatalf("mapped DLL or its retry marker lost: %v, %v", files, err)
		}
	}
}
