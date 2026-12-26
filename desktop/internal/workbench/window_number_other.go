//go:build !windows

package workbench

// allocateWorkspaceNumber is only needed by the Windows window title. Other platforms keep
// their existing window titles, so they allocate no number and hold no OS resource.
func allocateWorkspaceNumber(string) (int, func() error, error) {
	return 1, func() error { return nil }, nil
}
