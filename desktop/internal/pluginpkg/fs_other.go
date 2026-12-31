//go:build !windows

package pluginpkg

func isTransientLock(error) bool { return false }

func isTransientRemoveAllLock(error) bool { return false }
