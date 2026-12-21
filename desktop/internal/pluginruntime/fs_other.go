//go:build !windows

package pluginruntime

func isTransientRenameLock(error) bool { return false }
func isTransientRemoveLock(error) bool { return false }
