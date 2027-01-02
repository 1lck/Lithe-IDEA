// Package pacing decides how long work that follows typing waits for the next key.
//
// A fixed wait protects slow work: without it every key would start a search only for the next
// key to cancel it. The same wait is most of what the user sees when the work itself takes a few
// milliseconds. A Pace waits about as long as the work last took, so fast work answers at once and
// slow work still waits for a pause in the typing.
package pacing

import (
	"sync/atomic"
	"time"
)

// Pace remembers how long one kind of work takes. The zero value has measured nothing. It is safe
// for use from several goroutines.
type Pace struct {
	// nanoseconds is the remembered duration, zero before the first measurement. It is a plain
	// integer used atomically, so the state that holds a Pace may still be copied to print it.
	nanoseconds int64
}

// Wait is how long to wait for another key before starting the work, at most limit. Before the
// first measurement it is limit.
func (p *Pace) Wait(limit time.Duration) time.Duration {
	took := time.Duration(atomic.LoadInt64(&p.nanoseconds))
	if took == 0 {
		return limit
	}
	return min(took, limit)
}

// Took records a run that lasted d. Slow runs count at once and fast ones gradually, so one cheap
// query does not start expensive ones at every key. An unfinished run, one that was cancelled or
// failed, says only that the work takes at least d.
func (p *Pace) Took(d time.Duration, finished bool) {
	took := max(int64(d), 1)
	for {
		before := atomic.LoadInt64(&p.nanoseconds)
		after := took
		if before != 0 {
			after = max(took, before/2)
			if !finished {
				after = max(took, before)
			}
		} else if !finished {
			return
		}
		if atomic.CompareAndSwapInt64(&p.nanoseconds, before, after) {
			return
		}
	}
}
