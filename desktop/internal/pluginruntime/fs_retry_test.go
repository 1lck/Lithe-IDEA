package pluginruntime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrepareRetriesTransientStagingRenameLockAndReportsRecovery(t *testing.T) {
	body := zipArchive(t,
		member{name: "distribution/bin/worker", body: "working", mode: 0o755},
		member{name: "distribution/lib/src.zip", body: "sources"},
	)
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	transientErr := errors.New("simulated transient lock")
	var renameCalls, waitCalls atomic.Int32
	manager.hooks = &fsHooks{
		rename: func(src, dst string) error {
			if renameCalls.Add(1) <= 2 {
				return transientErr
			}
			return os.Rename(src, dst)
		},
		transientRenameErr: func(err error) bool { return errors.Is(err, transientErr) },
		wait: func(ctx context.Context, _ time.Duration) error {
			waitCalls.Add(1)
			return ctx.Err()
		},
	}

	var causes []error
	ctx := testContext(t)
	installed, err := manager.Prepare(ctx, artifact, validateBody("working"), func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	})
	if err != nil {
		t.Fatalf("Prepare failed on transient lock: %v", err)
	}
	if renameCalls.Load() != 3 || waitCalls.Load() != 2 {
		t.Fatalf("renameCalls=%d waitCalls=%d, want 3 and 2", renameCalls.Load(), waitCalls.Load())
	}
	if len(causes) != 1 || !errors.Is(causes[0], transientErr) || !strings.Contains(causes[0].Error(), "3 attempts") {
		t.Fatalf("reported causes = %v, want single recovery cause with attempt count", causes)
	}
	found, ok, err := manager.Find(ctx, artifact)
	if err != nil || !ok || found.Directory != installed.Directory {
		t.Fatalf("Find = %+v, %v, %v", found, ok, err)
	}
	entries, err := os.ReadDir(filepath.Join(manager.Root, artifact.CacheKey))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".staging-") {
			t.Fatalf("staging directory remained: %s", entry.Name())
		}
	}
}

func TestPrepareRenameNonTransientErrorFailsImmediately(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	permanentErr := errors.New("permanent failure")
	var renameCalls, waitCalls atomic.Int32
	manager.hooks = &fsHooks{
		rename: func(string, string) error {
			renameCalls.Add(1)
			return permanentErr
		},
		transientRenameErr: func(error) bool { return false },
		wait: func(context.Context, time.Duration) error {
			waitCalls.Add(1)
			return nil
		},
	}

	_, err := manager.Prepare(testContext(t), artifact, validateBody("working"), nil)
	if !errors.Is(err, permanentErr) {
		t.Fatalf("Prepare error = %v, want %v", err, permanentErr)
	}
	if renameCalls.Load() != 1 || waitCalls.Load() != 0 {
		t.Fatalf("renameCalls=%d waitCalls=%d, want 1 and 0", renameCalls.Load(), waitCalls.Load())
	}
	entries, err := os.ReadDir(filepath.Join(manager.Root, artifact.CacheKey))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".staging-") {
			t.Fatalf("staging directory remained after failure: %s", entry.Name())
		}
	}
}

func TestPrepareRenameRespectsContextCancellation(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	transientErr := errors.New("simulated transient lock")
	ctx, cancel := context.WithCancel(testContext(t))
	defer cancel()
	var renameCalls, removeCalls atomic.Int32
	var stagedPath string
	manager.hooks = &fsHooks{
		rename: func(src, _ string) error {
			stagedPath = src
			renameCalls.Add(1)
			return transientErr
		},
		removeAll: func(path string) error {
			if path == stagedPath && removeCalls.Add(1) == 1 {
				return transientErr
			}
			return os.RemoveAll(path)
		},
		transientRenameErr: func(err error) bool { return errors.Is(err, transientErr) },
		transientRemoveErr: func(err error) bool { return errors.Is(err, transientErr) },
		wait: func(waitCtx context.Context, _ time.Duration) error {
			if renameCalls.Load() == 1 {
				cancel()
			}
			return waitCtx.Err()
		},
	}

	_, err := manager.Prepare(ctx, artifact, validateBody("working"), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Prepare error = %v, want context.Canceled", err)
	}
	if renameCalls.Load() != 1 {
		t.Fatalf("renameCalls = %d, want 1", renameCalls.Load())
	}
	if removeCalls.Load() != 2 {
		t.Fatalf("cleanup removeCalls = %d, want 2", removeCalls.Load())
	}
	if _, statErr := os.Stat(stagedPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("staging remained after cancel cleanup: %v", statErr)
	}
}

func TestPrepareRenameExhaustsBudgetAndRetriesStagingCleanup(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	transientErr := errors.New("simulated persistent lock")
	var renameCalls, removeCalls atomic.Int32
	var stagedPath string
	manager.hooks = &fsHooks{
		rename: func(src, _ string) error {
			stagedPath = src
			renameCalls.Add(1)
			return transientErr
		},
		removeAll: func(path string) error {
			if path == stagedPath && removeCalls.Add(1) == 1 {
				return transientErr
			}
			return os.RemoveAll(path)
		},
		transientRenameErr: func(err error) bool { return errors.Is(err, transientErr) },
		transientRemoveErr: func(err error) bool { return errors.Is(err, transientErr) },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		renameBudget:       100 * time.Millisecond,
	}

	_, err := manager.Prepare(testContext(t), artifact, validateBody("working"), nil)
	if !errors.Is(err, transientErr) {
		t.Fatalf("Prepare error = %v, want wrapped %v", err, transientErr)
	}
	if renameCalls.Load() < 2 {
		t.Fatalf("renameCalls = %d, want multiple attempts", renameCalls.Load())
	}
	if !strings.Contains(err.Error(), "attempts") {
		t.Fatalf("error = %v, want attempt count", err)
	}
	if removeCalls.Load() != 2 {
		t.Fatalf("removeCalls = %d, want 2", removeCalls.Load())
	}
	if _, statErr := os.Stat(stagedPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("staging directory remained: %v", statErr)
	}
}

func TestPrepareContinuesWhenAbandonedStagingRemainsLocked(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	base := filepath.Join(manager.Root, artifact.CacheKey)
	abandoned := filepath.Join(base, ".staging-old")
	if err := os.MkdirAll(abandoned, 0o700); err != nil {
		t.Fatal(err)
	}
	lockErr := errors.New("abandoned file still scanned")
	manager.hooks = &fsHooks{
		removeAll: func(path string) error {
			if path == abandoned {
				return lockErr
			}
			return os.RemoveAll(path)
		},
		transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
		removeBudget:       50 * time.Millisecond,
	}

	var causes []error
	ctx := testContext(t)
	installed, err := manager.Prepare(ctx, artifact, validateBody("working"), func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	})
	if err != nil {
		t.Fatalf("Prepare blocked by locked abandoned staging: %v", err)
	}
	if len(causes) != 1 || !errors.Is(causes[0], lockErr) {
		t.Fatalf("causes = %v, want deferred abandoned cleanup diagnostic", causes)
	}
	if found, ok, err := manager.Find(ctx, artifact); err != nil || !ok || found.Directory != installed.Directory {
		t.Fatalf("Find = %+v, %v, %v", found, ok, err)
	}

	// Non-transient removal failure must still fail Prepare.
	otherBody := zipArchive(t, member{name: "distribution/bin/worker", body: "other", mode: 0o755})
	other := selected(otherBody, "zip", "2")
	other.URL += "-other"
	manager2, _ := testManager(t, map[string][]byte{other.URL: otherBody})
	abandoned2 := filepath.Join(manager2.Root, other.CacheKey, ".staging-bad")
	if err := os.MkdirAll(abandoned2, 0o700); err != nil {
		t.Fatal(err)
	}
	permanentErr := errors.New("unexpected filesystem error")
	manager2.hooks = &fsHooks{
		removeAll: func(path string) error {
			if path == abandoned2 {
				return permanentErr
			}
			return os.RemoveAll(path)
		},
		transientRemoveErr: func(error) bool { return false },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	if _, err := manager2.Prepare(ctx, other, validateBody("other"), nil); !errors.Is(err, permanentErr) {
		t.Fatalf("Prepare error = %v, want %v", err, permanentErr)
	}
}

func TestInstallToRetriesTransientRenameLock(t *testing.T) {
	body := zipArchive(t,
		member{name: "distribution/bin/worker", body: "working", mode: 0o755},
		member{name: "distribution/lib/src.zip", body: "sources"},
	)
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	transientErr := errors.New("simulated transient lock")
	var renameCalls atomic.Int32
	manager.hooks = &fsHooks{
		rename: func(src, dst string) error {
			if renameCalls.Add(1) <= 2 {
				return transientErr
			}
			return os.Rename(src, dst)
		},
		transientRenameErr: func(err error) bool { return errors.Is(err, transientErr) },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	target := filepath.Join(t.TempDir(), "installed-worker")
	var causes []error
	installed, err := manager.InstallTo(testContext(t), artifact, target, validateBody("working"), func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	})
	if err != nil {
		t.Fatalf("InstallTo failed on transient lock: %v", err)
	}
	if installed.Directory != target || renameCalls.Load() != 3 {
		t.Fatalf("installed=%+v renameCalls=%d", installed, renameCalls.Load())
	}
	if len(causes) != 1 || !errors.Is(causes[0], transientErr) || !strings.Contains(causes[0].Error(), "3 attempts") {
		t.Fatalf("causes = %v, want single recovery cause", causes)
	}
	siblings, err := os.ReadDir(filepath.Dir(target))
	if err != nil || len(siblings) != 1 {
		t.Fatalf("staging remained beside target: %v, %v", siblings, err)
	}
}
