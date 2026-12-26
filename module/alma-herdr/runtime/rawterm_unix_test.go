//go:build unix

package runtime

import (
	"fmt"
	"os/exec"
)

// rawTerminal has the terminal of this process hand over keys one by one.
func rawTerminal() error {
	bsd, err := exec.Command("stty", "-f", "/dev/tty", "raw", "-echo").CombinedOutput()
	if err == nil {
		return nil
	}
	if gnu, err := exec.Command("stty", "-F", "/dev/tty", "raw", "-echo").CombinedOutput(); err != nil {
		return fmt.Errorf("stty: %s %s", bsd, gnu)
	}
	return nil
}
