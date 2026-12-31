package pluginpkg

import (
	"errors"
	"testing"
	"time"
)

func withTestFSOps(t *testing.T, mutate func(*fsOps)) {
	t.Helper()
	prev := activeFSOps
	next := prev
	mutate(&next)
	activeFSOps = next
	t.Cleanup(func() { activeFSOps = prev })
}

func TestRetryFSOpRecoversFromTransientLock(t *testing.T) {
	transient := errors.New("transient lock")
	now := time.Unix(1000, 0)
	var sleeps []time.Duration
	attempts := 0
	err := retryFSOp(
		time.Second,
		func() time.Time { return now },
		func(err error) bool { return errors.Is(err, transient) },
		func(d time.Duration) {
			sleeps = append(sleeps, d)
			now = now.Add(d)
		},
		func() error {
			attempts++
			if attempts < 3 {
				return transient
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("retryFSOp = %v, want nil", err)
	}
	if attempts != 3 || len(sleeps) != 2 {
		t.Fatalf("attempts=%d sleeps=%v, want 3 attempts and 2 sleeps", attempts, sleeps)
	}
}

func TestRetryFSOpStopsAtBudgetAndSkipsNonTransientErrors(t *testing.T) {
	transient := errors.New("transient lock")
	permanent := errors.New("permanent failure")
	now := time.Unix(1000, 0)
	attempts := 0
	err := retryFSOp(
		50*time.Millisecond,
		func() time.Time { return now },
		func(err error) bool { return errors.Is(err, transient) },
		func(d time.Duration) { now = now.Add(d) },
		func() error {
			attempts++
			return transient
		},
	)
	if !errors.Is(err, transient) {
		t.Fatalf("err = %v, want transient", err)
	}
	if attempts < 2 {
		t.Fatalf("attempts = %d, want at least 2 before budget exhaustion", attempts)
	}

	nonTransientAttempts := 0
	err = retryFSOp(
		time.Second,
		func() time.Time { return now },
		func(err error) bool { return errors.Is(err, transient) },
		func(time.Duration) { t.Fatal("unexpected sleep on non-transient error") },
		func() error {
			nonTransientAttempts++
			return permanent
		},
	)
	if !errors.Is(err, permanent) || nonTransientAttempts != 1 {
		t.Fatalf("non-transient err=%v attempts=%d, want permanent in 1 attempt", err, nonTransientAttempts)
	}
}
