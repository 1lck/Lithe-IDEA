package crashorigin

import (
	"os"
	"syscall"
)

func abortWaitingChild(child *os.Process) error {
	return child.Signal(syscall.SIGABRT)
}
