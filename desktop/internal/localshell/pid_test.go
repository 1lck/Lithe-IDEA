//go:build !windows

package localshell

import (
	"strconv"
	"strings"
	"testing"
)

func TestShellExposesStartedPID(t *testing.T) {
	shell, wakes := start(t, Config{
		Shell: "/bin/sh",
		Args:  []string{"-c", "echo PID=$$"},
	})
	pid := shell.PID()
	if pid <= 0 {
		t.Fatalf("Shell.PID() = %d, want > 0", pid)
	}
	output := until(t, shell, wakes, "PID="+strconv.Itoa(pid))
	if !strings.Contains(output, "PID="+strconv.Itoa(pid)) {
		t.Fatalf("output %q did not contain PID=%d", output, pid)
	}
}
