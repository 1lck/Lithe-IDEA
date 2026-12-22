//go:build darwin || linux

package nativeplugin

import (
	"sync"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// A library built with Go brings a second runtime, and initializing it installs
// that runtime's SIGURG handler process-wide without forwarding. This process's
// runtime uses SIGURG to preempt goroutines, so afterwards one call-free loop
// would hold up every garbage collection. The host keeps its own handler. The
// library's runtime then ignores its lost signals and preempts only at calls, as
// with GODEBUG=asyncpreemptoff=1. Windows preempts without signals.

// sigactionBuffer is larger than the C library's struct sigaction on every
// supported system. The host copies it back unread, so its layout is irrelevant.
type sigactionBuffer [256]byte

var hostPreemption struct {
	sync.Mutex
	call    func(signal int32, act, old *sigactionBuffer) int32
	handler sigactionBuffer
}

// keepPreemption records the host's handler. Call it before mapping a library.
func keepPreemption() error {
	h := &hostPreemption
	h.Lock()
	defer h.Unlock()
	if h.call != nil {
		return nil
	}
	address, err := purego.Dlsym(purego.RTLD_DEFAULT, "sigaction")
	if err != nil {
		return err
	}
	var call func(int32, *sigactionBuffer, *sigactionBuffer) int32
	purego.RegisterFunc(&call, address)
	if call(int32(unix.SIGURG), nil, &h.handler) != 0 {
		return unix.EINVAL
	}
	h.call = call
	return nil
}

// restorePreemption puts the host's handler back if a library replaced it. A Go
// library initializes on its own thread after dlopen returns, but every call into
// it waits for that. So call this after the first call into a library.
func restorePreemption() error {
	h := &hostPreemption
	h.Lock()
	defer h.Unlock()
	if h.call == nil {
		return nil
	}
	var current sigactionBuffer
	if h.call(int32(unix.SIGURG), nil, &current) != 0 {
		return unix.EINVAL
	}
	if current != h.handler && h.call(int32(unix.SIGURG), &h.handler, nil) != 0 {
		return unix.EINVAL
	}
	return nil
}
