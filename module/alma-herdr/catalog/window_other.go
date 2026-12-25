//go:build !windows

package catalog

import "os/exec"

func hideWindow(*exec.Cmd) {}
