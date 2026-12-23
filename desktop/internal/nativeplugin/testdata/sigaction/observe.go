//go:build cgo && (darwin || linux)

// Package sigaction observes the host's signal disposition for the native
// loader test. Use the platform headers independently of the loader's buffer.
package sigaction

/*
#include <signal.h>
#include <stdint.h>
#include <stddef.h>

typedef struct {
	uintptr_t handler;
	int flags;
	unsigned char mask[NSIG];
} action_snapshot;

static int read_preemption(action_snapshot *out) {
	struct sigaction action;
	if (sigaction(SIGURG, NULL, &action) != 0) return -1;
	out->flags = action.sa_flags;
	out->handler = (action.sa_flags & SA_SIGINFO)
		? (uintptr_t)action.sa_sigaction : (uintptr_t)action.sa_handler;
	for (int sig = 1; sig < NSIG; sig++) {
		int member = sigismember(&action.sa_mask, sig);
		if (member == -1) return -1;
		out->mask[sig] = member != 0;
	}
	return 0;
}
*/
import "C"

// Action contains only the fields defined by sigaction. Neither padding nor
// the unused portion of libc's sigset_t describes a signal disposition.
type Action C.action_snapshot

func (a Action) Handler() uintptr { return uintptr(a.handler) }

func ReadPreemption() (Action, error) {
	var a C.action_snapshot
	if rc, err := C.read_preemption(&a); rc != 0 {
		return Action{}, err
	}
	return Action(a), nil
}
