//go:build darwin

package nativeplugin

import "os"

// snapshotRoots keeps the default temp directory; macOS has no noexec mount
// flag for dlopen to trip over.
func snapshotRoots() []string { return []string{os.TempDir()} }

func snapshotExecutable(string) error { return nil }
