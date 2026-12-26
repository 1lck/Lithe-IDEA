//go:build windows

package pluginruntime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func openWithoutShareDelete(t *testing.T, path string) func() {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(
		name,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		t.Fatalf("CreateFile(%s): %v", path, err)
	}
	var closed atomic.Bool
	release := func() {
		if closed.CompareAndSwap(false, true) {
			if err := windows.CloseHandle(handle); err != nil {
				t.Errorf("CloseHandle(%s): %v", path, err)
			}
		}
	}
	t.Cleanup(release)
	return release
}

func TestWindowsPrepareRecoversWhenScannerHoldsExtractedFile(t *testing.T) {
	body := zipArchive(t,
		member{name: "distribution/bin/worker", body: "working", mode: 0o755},
		member{name: "distribution/lib/src.zip", body: "sources"},
	)
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	var release func()
	var renameCalls atomic.Int32
	var firstErr error
	manager.hooks = &fsHooks{
		rename: func(src, dst string) error {
			err := os.Rename(src, dst)
			if renameCalls.Add(1) == 1 {
				firstErr = err
				if release != nil {
					release()
				}
			}
			return err
		},
		wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	ctx := testContext(t)
	var causes []error
	installed, err := manager.Prepare(ctx, artifact, func(ctx context.Context, staged Installation) error {
		if err := validateBody("working")(ctx, staged); err != nil {
			return err
		}
		release = openWithoutShareDelete(t, filepath.Join(staged.Directory, "lib", "src.zip"))
		return nil
	}, func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	})
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if !errors.Is(firstErr, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("first rename error = %v, want ERROR_ACCESS_DENIED", firstErr)
	}
	if renameCalls.Load() != 2 {
		t.Fatalf("renameCalls = %d, want 2", renameCalls.Load())
	}
	if len(causes) != 1 || !errors.Is(causes[0], windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("causes = %v, want single ERROR_ACCESS_DENIED recovery cause", causes)
	}
	if found, ok, err := manager.Find(ctx, artifact); err != nil || !ok || found.Directory != installed.Directory {
		t.Fatalf("Find = %+v, %v, %v", found, ok, err)
	}
}

func TestWindowsInstallToRecoversWhenScannerHoldsExtractedFile(t *testing.T) {
	body := zipArchive(t,
		member{name: "distribution/bin/worker", body: "working", mode: 0o755},
		member{name: "distribution/lib/src.zip", body: "sources"},
	)
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	var release func()
	var renameCalls atomic.Int32
	var firstErr error
	manager.hooks = &fsHooks{
		rename: func(src, dst string) error {
			err := os.Rename(src, dst)
			if renameCalls.Add(1) == 1 {
				firstErr = err
				if release != nil {
					release()
				}
			}
			return err
		},
		wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	target := filepath.Join(t.TempDir(), "installed-worker")
	var causes []error
	installed, err := manager.InstallTo(testContext(t), artifact, target, func(ctx context.Context, staged Installation) error {
		if err := validateBody("working")(ctx, staged); err != nil {
			return err
		}
		release = openWithoutShareDelete(t, filepath.Join(staged.Directory, "lib", "src.zip"))
		return nil
	}, func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	})
	if err != nil {
		t.Fatalf("InstallTo failed: %v", err)
	}
	if installed.Directory != target {
		t.Fatalf("installed directory = %q, want %q", installed.Directory, target)
	}
	if !errors.Is(firstErr, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("first rename error = %v, want ERROR_ACCESS_DENIED", firstErr)
	}
	if renameCalls.Load() != 2 {
		t.Fatalf("renameCalls = %d, want 2", renameCalls.Load())
	}
	if len(causes) != 1 || !errors.Is(causes[0], windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("causes = %v, want single ERROR_ACCESS_DENIED recovery cause", causes)
	}
}

func TestWindowsRemoveStagingRecoversFromSharingViolation(t *testing.T) {
	dir := t.TempDir()
	libDir := filepath.Join(dir, "lib")
	if err := os.MkdirAll(libDir, 0o700); err != nil {
		t.Fatal(err)
	}
	lockedFile := filepath.Join(libDir, "src.zip")
	if err := os.WriteFile(lockedFile, []byte("sources"), 0o600); err != nil {
		t.Fatal(err)
	}
	release := openWithoutShareDelete(t, lockedFile)
	var calls atomic.Int32
	var firstErr error
	manager := &Manager{
		hooks: &fsHooks{
			removeAll: func(path string) error {
				err := os.RemoveAll(path)
				if calls.Add(1) == 1 {
					firstErr = err
					release()
				}
				return err
			},
			wait: func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		},
	}
	attempts, recoveredErr, err := manager.removeStaging(testContext(t), dir)
	if err != nil {
		t.Fatalf("removeStaging failed: %v", err)
	}
	if !errors.Is(firstErr, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("first remove error = %v, want ERROR_SHARING_VIOLATION", firstErr)
	}
	if attempts != 2 || !errors.Is(recoveredErr, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("attempts=%d recoveredErr=%v", attempts, recoveredErr)
	}
	if _, statErr := os.Stat(dir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("directory still exists: %v", statErr)
	}
}
