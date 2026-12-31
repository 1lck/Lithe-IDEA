//go:build windows

package pluginpkg

import (
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsUninstallRecoversWhenConcurrentReaderHoldsManifest(t *testing.T) {
	root := t.TempDir()
	const id, version = "dev.lithe.test.win-manifest-lock", "1.0.0"
	if _, err := Install(root, id, version, newStaging(t, root)); err != nil {
		t.Fatal(err)
	}
	manifestFile, err := os.Open(filepath.Join(root, id, version, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var closed atomic.Bool
	closeManifest := func() {
		if closed.CompareAndSwap(false, true) {
			if err := manifestFile.Close(); err != nil {
				t.Errorf("close manifest: %v", err)
			}
		}
	}
	t.Cleanup(closeManifest)

	var renameCalls atomic.Int32
	var firstErr error
	withTestFSOps(t, func(ops *fsOps) {
		ops.wait = func(time.Duration) {}
		ops.rename = func(oldpath, newpath string) error {
			err := os.Rename(oldpath, newpath)
			if renameCalls.Add(1) == 1 {
				firstErr = err
				closeManifest()
			}
			return err
		}
	})

	if err := Uninstall(root, id, version); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if !errors.Is(firstErr, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("first rename error = %v, want ERROR_ACCESS_DENIED", firstErr)
	}
	if renameCalls.Load() != 2 {
		t.Fatalf("renameCalls = %d, want 2", renameCalls.Load())
	}
	if _, err := os.Stat(filepath.Join(root, id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plugin ID directory survived: %v", err)
	}
}

func TestWindowsUninstallRecoversWhenConcurrentReaderHoldsIDDirectory(t *testing.T) {
	root := t.TempDir()
	const id, version = "dev.lithe.test.win-id-dir-lock", "1.0.0"
	if _, err := Install(root, id, version, newStaging(t, root)); err != nil {
		t.Fatal(err)
	}
	idDir := filepath.Join(root, id)
	dirHandle, err := os.Open(idDir)
	if err != nil {
		t.Fatal(err)
	}
	var closed atomic.Bool
	closeDir := func() {
		if closed.CompareAndSwap(false, true) {
			if err := dirHandle.Close(); err != nil {
				t.Errorf("close id dir: %v", err)
			}
		}
	}
	t.Cleanup(closeDir)

	var removeCalls atomic.Int32
	var firstErr error
	withTestFSOps(t, func(ops *fsOps) {
		ops.wait = func(time.Duration) {}
		ops.remove = func(path string) error {
			err := os.Remove(path)
			if path == idDir && removeCalls.Add(1) == 1 {
				firstErr = err
				closeDir()
			}
			return err
		}
	})

	if err := Uninstall(root, id, version); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if !isTransientLock(firstErr) {
		t.Fatalf("first id-dir remove error = %v, want transient Windows lock", firstErr)
	}
	if removeCalls.Load() != 2 {
		t.Fatalf("id-dir removeCalls = %d, want 2", removeCalls.Load())
	}
	if _, err := os.Stat(idDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty plugin ID directory survived: %v", err)
	}
}

func TestWindowsUninstallDoesNotRetryNonEmptyIDDirectory(t *testing.T) {
	root := t.TempDir()
	const id = "dev.lithe.test.win-multi-version"
	for _, version := range []string{"1.0.0", "1.1.0"} {
		if _, err := Install(root, id, version, newStaging(t, root)); err != nil {
			t.Fatal(err)
		}
	}
	idDir := filepath.Join(root, id)
	var removeCalls atomic.Int32
	withTestFSOps(t, func(ops *fsOps) {
		ops.wait = func(time.Duration) { t.Fatal("unexpected retry wait when another version remains") }
		ops.remove = func(path string) error {
			if path == idDir {
				removeCalls.Add(1)
			}
			return os.Remove(path)
		}
	})

	if err := Uninstall(root, id, "1.0.0"); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	if removeCalls.Load() != 1 {
		t.Fatalf("id-dir removeCalls = %d, want 1", removeCalls.Load())
	}
	if _, err := os.Stat(filepath.Join(idDir, "1.1.0", ManifestFile)); err != nil {
		t.Fatalf("remaining version missing: %v", err)
	}
}
