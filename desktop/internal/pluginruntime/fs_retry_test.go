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

func TestRetryTransientOpBackoffScheduleClampingAndWallClock(t *testing.T) {
	transientErr := errors.New("transient")
	var delays []time.Duration
	attempts, _, spent, err := retryTransientOp(
		testContext(t),
		1000*time.Millisecond,
		false,
		func() time.Time { return time.Unix(0, 0) },
		func(err error) bool { return errors.Is(err, transientErr) },
		func(_ context.Context, d time.Duration) error {
			delays = append(delays, d)
			return nil
		},
		func() error { return transientErr },
	)
	if !errors.Is(err, transientErr) || attempts != 8 {
		t.Fatalf("attempts=%d err=%v, want 8 and transientErr", attempts, err)
	}
	want := []time.Duration{
		25 * time.Millisecond,
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		250 * time.Millisecond,
		250 * time.Millisecond,
		125 * time.Millisecond,
	}
	if len(delays) != len(want) || spent != 1000*time.Millisecond {
		t.Fatalf("delays=%v spent=%v, want %v and 1s", delays, spent, want)
	}
	for i := range want {
		if delays[i] != want[i] {
			t.Fatalf("delay[%d]=%v, want %v (all=%v)", i, delays[i], want[i], delays)
		}
	}

	// Wall-clock time spent inside op() counts against the budget.
	now := time.Unix(0, 0)
	var opCalls int
	delays = nil
	_, _, spent, err = retryTransientOp(
		testContext(t),
		100*time.Millisecond,
		false,
		func() time.Time { return now },
		func(err error) bool { return errors.Is(err, transientErr) },
		func(_ context.Context, d time.Duration) error {
			delays = append(delays, d)
			now = now.Add(d)
			return nil
		},
		func() error {
			opCalls++
			now = now.Add(60 * time.Millisecond)
			return transientErr
		},
	)
	if !errors.Is(err, transientErr) || opCalls != 2 || len(delays) != 1 || delays[0] != 25*time.Millisecond || spent < 100*time.Millisecond {
		t.Fatalf("wall-clock budget: opCalls=%d delays=%v spent=%v err=%v", opCalls, delays, spent, err)
	}
}

func TestRetryTransientOpDeadlineExceededPreservesLockError(t *testing.T) {
	transientErr := errors.New("lock held")
	_, _, _, err := retryTransientOp(
		testContext(t),
		500*time.Millisecond,
		false,
		func() time.Time { return time.Unix(0, 0) },
		func(err error) bool { return errors.Is(err, transientErr) },
		func(context.Context, time.Duration) error { return context.DeadlineExceeded },
		func() error { return transientErr },
	)
	if !errors.Is(err, transientErr) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want both transientErr and context.DeadlineExceeded", err)
	}
}

func TestPrepareCleanupCancelledMidRetryPreservesOriginalAndLockErrors(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	permanentErr := errors.New("permanent rename failure")
	lockErr := errors.New("cleanup lock")
	ctx, cancel := context.WithCancel(testContext(t))
	defer cancel()
	var removeCalls atomic.Int32
	manager.hooks = &fsHooks{
		rename: func(string, string) error { return permanentErr },
		removeAll: func(string) error {
			removeCalls.Add(1)
			return lockErr
		},
		transientRenameErr: func(error) bool { return false },
		transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
		wait: func(waitCtx context.Context, _ time.Duration) error {
			cancel()
			return waitCtx.Err()
		},
	}

	_, err := manager.Prepare(ctx, artifact, validateBody("working"), nil)
	if !errors.Is(err, permanentErr) || !errors.Is(err, lockErr) {
		t.Fatalf("err=%v, want both permanentErr and lockErr", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatalf("mid-cleanup cancellation poisoned error with context.Canceled: %v", err)
	}
	if removeCalls.Load() != 1 {
		t.Fatalf("removeCalls=%d, want 1", removeCalls.Load())
	}
}

func TestRemoveCleanupWhenAlreadyCancelledExhaustsShortBudgetAndPreservesLock(t *testing.T) {
	ctx, cancel := context.WithCancel(testContext(t))
	cancel()
	lockErr := errors.New("scanner still holds file")
	var waitedTotal time.Duration
	var calls int
	manager := &Manager{
		hooks: &fsHooks{
			removeAll: func(string) error {
				calls++
				return lockErr
			},
			transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
			now:                func() time.Time { return time.Unix(0, 0) },
			wait: func(waitCtx context.Context, d time.Duration) error {
				if waitCtx.Err() != nil {
					t.Fatalf("already-cancelled cleanup wait received cancelled ctx: %v", waitCtx.Err())
				}
				waitedTotal += d
				return nil
			},
			cancelledBudget: 100 * time.Millisecond,
		},
	}
	err := manager.removeCleanup(ctx, filepath.Join(t.TempDir(), ".staging-cancelled"))
	if !errors.Is(err, lockErr) || errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v, want lockErr without context.Canceled", err)
	}
	if waitedTotal != 100*time.Millisecond || calls < 2 {
		t.Fatalf("waitedTotal=%v calls=%d, want 100ms and multiple attempts", waitedTotal, calls)
	}
}

func TestRemoveAbandonedSharesBudgetAndRecoversAcrossEntries(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	base := filepath.Join(manager.Root, artifact.CacheKey)
	lockedA := filepath.Join(base, ".staging-a")
	lockedB := filepath.Join(base, ".staging-b")
	unlockedC := filepath.Join(base, ".archive.c")
	for _, p := range []string{lockedA, lockedB} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(unlockedC, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockErr := errors.New("still locked")
	var waitedTotal time.Duration
	var archiveCalls int
	manager.hooks = &fsHooks{
		removeAll: func(path string) error {
			if path == lockedA || path == lockedB {
				return lockErr
			}
			if path == unlockedC {
				archiveCalls++
				if archiveCalls == 1 {
					return lockErr
				}
			}
			return os.RemoveAll(path)
		},
		transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
		now:                func() time.Time { return time.Unix(0, 0) },
		wait: func(ctx context.Context, d time.Duration) error {
			waitedTotal += d
			return ctx.Err()
		},
		removeBudget: 100 * time.Millisecond,
	}
	var causes []error
	if _, err := manager.Prepare(testContext(t), artifact, validateBody("working"), func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	}); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if waitedTotal > 100*time.Millisecond {
		t.Fatalf("shared budget exceeded: waited %v across multiple locked entries", waitedTotal)
	}
	if len(causes) < 2 {
		t.Fatalf("causes=%v, want diagnostics for deferred/recovered abandoned entries", causes)
	}
}

func TestRemoveAbandonedReportsAndRecoversLockedArchiveTemp(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	base := filepath.Join(manager.Root, artifact.CacheKey)
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	archiveTemp := filepath.Join(base, ".archive.temp")
	if err := os.WriteFile(archiveTemp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}
	lockErr := errors.New("archive scanned")
	var calls int
	manager.hooks = &fsHooks{
		removeAll: func(path string) error {
			if path == archiveTemp && calls == 0 {
				calls++
				return lockErr
			}
			return os.RemoveAll(path)
		},
		transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	var causes []error
	if _, err := manager.Prepare(testContext(t), artifact, validateBody("working"), func(p Progress) {
		if p.Cause != nil {
			causes = append(causes, p.Cause)
		}
	}); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if len(causes) != 1 || !strings.Contains(causes[0].Error(), "removed abandoned runtime entry") {
		t.Fatalf("causes=%v, want generic runtime entry recovery message", causes)
	}
}

func TestInstallToRetriesTransientEmptyTargetRemove(t *testing.T) {
	body := zipArchive(t, member{name: "distribution/bin/worker", body: "working", mode: 0o755})
	artifact := selected(body, "zip", "1")
	manager, _ := testManager(t, map[string][]byte{artifact.URL: body})
	target := filepath.Join(t.TempDir(), "empty-target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	lockErr := errors.New("empty dir locked")
	var removeCalls int
	manager.hooks = &fsHooks{
		remove: func(path string) error {
			if path == target {
				removeCalls++
				if removeCalls == 1 {
					return lockErr
				}
			}
			return os.Remove(path)
		},
		transientRemoveErr: func(err error) bool { return errors.Is(err, lockErr) },
		wait:               func(ctx context.Context, _ time.Duration) error { return ctx.Err() },
	}
	if _, err := manager.InstallTo(testContext(t), artifact, target, validateBody("working"), nil); err != nil {
		t.Fatalf("InstallTo failed: %v", err)
	}
	if removeCalls != 2 {
		t.Fatalf("removeCalls=%d, want 2", removeCalls)
	}
}
