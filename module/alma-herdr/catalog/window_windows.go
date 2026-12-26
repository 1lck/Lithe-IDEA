package catalog

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console from flashing up behind the app.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
