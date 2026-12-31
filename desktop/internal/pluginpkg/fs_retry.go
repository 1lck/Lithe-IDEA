package pluginpkg

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

const (
	fsRetryBudget       = 5 * time.Second
	fsRetryInitialDelay = 10 * time.Millisecond
	fsRetryMaxDelay     = 200 * time.Millisecond
)

type fsOps struct {
	rename                   func(oldpath, newpath string) error
	remove                   func(path string) error
	removeAll                func(path string) error
	isTransientLock          func(error) bool
	isTransientRemoveAllLock func(error) bool
	wait                     func(time.Duration)
	now                      func() time.Time
	budget                   time.Duration
}

var activeFSOps = fsOps{
	rename:                   os.Rename,
	remove:                   os.Remove,
	removeAll:                os.RemoveAll,
	isTransientLock:          isTransientLock,
	isTransientRemoveAllLock: isTransientRemoveAllLock,
	wait:                     time.Sleep,
	now:                      time.Now,
	budget:                   fsRetryBudget,
}

func retryFSOp(budget time.Duration, nowFn func() time.Time, retryable func(error) bool, waitFn func(time.Duration), op func() error) error {
	start := nowFn()
	delay := fsRetryInitialDelay
	var waited time.Duration
	for {
		err := op()
		if err == nil || !retryable(err) {
			return err
		}
		elapsed := max(waited, nowFn().Sub(start))
		remaining := budget - elapsed
		if remaining <= 0 {
			return err
		}
		sleep := min(delay, remaining)
		waitFn(sleep)
		waited += sleep
		delay = min(delay*2, fsRetryMaxDelay)
	}
}

func renameWithRetry(oldpath, newpath string) error {
	ops := activeFSOps
	return retryFSOp(ops.budget, ops.now, ops.isTransientLock, ops.wait, func() error {
		return ops.rename(oldpath, newpath)
	})
}

func removeEmptyDirWithRetry(path string) error {
	ops := activeFSOps
	return retryFSOp(ops.budget, ops.now, ops.isTransientLock, ops.wait, func() error {
		err := ops.remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	})
}

func removeAllWithRetry(path string) error {
	ops := activeFSOps
	return retryFSOp(ops.budget, ops.now, ops.isTransientRemoveAllLock, ops.wait, func() error {
		return ops.removeAll(path)
	})
}
