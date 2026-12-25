// Package nativeroot confines filesystem operations to an opened root directory.
//
// On Unix systems it delegates directly to Go's [os.Root]. On Windows it uses
// [os.Root] first and, when a filesystem minifilter such as Sangfor UEM's
// secure workspace intercepts NtCreateFile with STATUS_REPARSE under
// OBJ_DONT_REPARSE (which Go maps to syscall.ELOOP), verifies that no path
// segment beneath the root is an on-disk NTFS reparse point before performing
// the operation without OBJ_DONT_REPARSE.
//
// Note: Windows Minifilter 兼容边界与原因见 .agents/notes/implemented/bug-fix/2026-12-25-windows-minifilter-reparse-nativeroot.md
package nativeroot

import "os"

// Open opens dir as a confined filesystem root.
func Open(dir string) (*Root, error) {
	return openRoot(dir)
}

// Name returns the directory name presented to Open.
func (r *Root) Name() string {
	return r.root.Name()
}

// Close closes the underlying root handle.
func (r *Root) Close() error {
	return r.root.Close()
}

// Open opens the named file in the root for reading.
func (r *Root) Open(name string) (*os.File, error) {
	return r.OpenFile(name, os.O_RDONLY, 0)
}
