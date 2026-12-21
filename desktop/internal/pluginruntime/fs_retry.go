package pluginruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	renameRetryBudget          = 30 * time.Second
	removeRetryBudget          = 5 * time.Second
	cancelledRemoveRetryBudget = 500 * time.Millisecond
	retryInitialDelay          = 25 * time.Millisecond
	retryMaxDelay              = 250 * time.Millisecond
)

type fsHooks struct {
	rename             func(oldpath, newpath string) error
	removeAll          func(path string) error
	transientRenameErr func(error) bool
	transientRemoveErr func(error) bool
	wait               func(context.Context, time.Duration) error
	renameBudget       time.Duration
	removeBudget       time.Duration
	cancelledBudget    time.Duration
}

func waitWithContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (m *Manager) renameFn() func(string, string) error {
	if m != nil && m.hooks != nil && m.hooks.rename != nil {
		return m.hooks.rename
	}
	return os.Rename
}

func (m *Manager) removeAllFn() func(string) error {
	if m != nil && m.hooks != nil && m.hooks.removeAll != nil {
		return m.hooks.removeAll
	}
	return os.RemoveAll
}

func (m *Manager) isTransientRenameErr(err error) bool {
	if m != nil && m.hooks != nil && m.hooks.transientRenameErr != nil {
		return m.hooks.transientRenameErr(err)
	}
	return isTransientRenameLock(err)
}

func (m *Manager) isTransientRemoveErr(err error) bool {
	if m != nil && m.hooks != nil && m.hooks.transientRemoveErr != nil {
		return m.hooks.transientRemoveErr(err)
	}
	return isTransientRemoveLock(err)
}

func (m *Manager) waitFn() func(context.Context, time.Duration) error {
	if m != nil && m.hooks != nil && m.hooks.wait != nil {
		return m.hooks.wait
	}
	return waitWithContext
}

func (m *Manager) renameBudget() time.Duration {
	if m != nil && m.hooks != nil && m.hooks.renameBudget > 0 {
		return m.hooks.renameBudget
	}
	return renameRetryBudget
}

func (m *Manager) removeBudget() time.Duration {
	if m != nil && m.hooks != nil && m.hooks.removeBudget > 0 {
		return m.hooks.removeBudget
	}
	return removeRetryBudget
}

func (m *Manager) cancelledRemoveBudget() time.Duration {
	if m != nil && m.hooks != nil && m.hooks.cancelledBudget > 0 {
		return m.hooks.cancelledBudget
	}
	return cancelledRemoveRetryBudget
}

func retryTransientOp(ctx context.Context, budget time.Duration, retryable func(error) bool, waitFn func(context.Context, time.Duration) error, op func() error) (attempts int, recoveredErr error, err error) {
	delay := retryInitialDelay
	var waited time.Duration
	var firstErr, lastErr error
	for {
		attempts++
		err = op()
		if err == nil {
			return attempts, firstErr, nil
		}
		if !retryable(err) {
			return attempts, nil, err
		}
		if firstErr == nil {
			firstErr = err
		}
		lastErr = err
		remaining := budget - waited
		if remaining <= 0 {
			if attempts == 1 {
				return attempts, nil, err
			}
			return attempts, nil, fmt.Errorf("after %d attempts: %w", attempts, lastErr)
		}
		sleep := min(delay, remaining)
		if waitErr := waitFn(ctx, sleep); waitErr != nil {
			if errors.Is(waitErr, context.Canceled) {
				return attempts, nil, waitErr
			}
			return attempts, nil, errors.Join(fmt.Errorf("after %d attempts: %w", attempts, lastErr), waitErr)
		}
		waited += sleep
		delay = min(delay*2, retryMaxDelay)
	}
}

func (m *Manager) renameStaging(ctx context.Context, src, dst string) (attempts int, recoveredErr error, err error) {
	rename := m.renameFn()
	return retryTransientOp(ctx, m.renameBudget(), m.isTransientRenameErr, m.waitFn(), func() error {
		return rename(src, dst)
	})
}

func (m *Manager) removeStaging(ctx context.Context, path string) (attempts int, recoveredErr error, err error) {
	return m.removeStagingWithBudget(ctx, path, m.removeBudget())
}

func (m *Manager) removeStagingWithBudget(ctx context.Context, path string, budget time.Duration) (attempts int, recoveredErr error, err error) {
	removeAll := m.removeAllFn()
	return retryTransientOp(ctx, budget, m.isTransientRemoveErr, m.waitFn(), func() error {
		return removeAll(path)
	})
}

func (m *Manager) removeCleanup(ctx context.Context, path string) error {
	cleanupCtx := ctx
	budget := m.removeBudget()
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		budget = m.cancelledRemoveBudget()
		cleanupCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), budget)
		defer cancel()
	}
	_, _, err := m.removeStagingWithBudget(cleanupCtx, path, budget)
	return err
}
