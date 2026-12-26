//go:build darwin

package nativeplugin

import "os"

// snapshotRoots keeps the default temp directory; macOS has no noexec mount
// flag for dlopen to trip over.
func snapshotRoots() ([]string, error) { return []string{os.TempDir()}, nil }

func snapshotExecutable(string) error { return nil }
