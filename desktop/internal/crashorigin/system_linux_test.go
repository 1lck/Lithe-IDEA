package crashorigin

import (
	"os"

	"golang.org/x/sys/unix"
)

func abortWaitingChild(child *os.Process) error {
	// A process-wide signal can land on a thread of the plugin's Go runtime,
	// which has no host crash output. The child locks its plugin call to the
	// startup thread in init. On Linux that thread's ID is the process ID.
	return unix.Tgkill(child.Pid, child.Pid, unix.SIGABRT)
}
