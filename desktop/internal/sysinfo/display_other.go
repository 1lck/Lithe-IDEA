//go:build !darwin && !windows

package sysinfo

import "errors"

// ReadsRefreshRate says whether WindowRefreshRate can read the rate on this system.
const ReadsRefreshRate = false

func windowRefreshRate(WindowFrame) (int, error) { return 0, errors.ErrUnsupported }
