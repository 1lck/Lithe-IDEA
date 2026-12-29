//go:build darwin

package editorperf

/*
#include <pthread/qos.h>
*/
import "C"

// InteractiveThread gives the calling thread the scheduling class of a window's main thread
// (user-interactive), and reports whether it did. A benchmark's thread has the default class,
// which the system makes wait behind other programs' work when the machine is busy; the thread
// that paints a window does not wait with them. The caller is bound to its thread
// (runtime.LockOSThread), or the class is some other goroutine's.
func InteractiveThread() bool {
	return C.pthread_set_qos_class_self_np(C.QOS_CLASS_USER_INTERACTIVE, 0) == 0
}
