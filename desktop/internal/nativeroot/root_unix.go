//go:build !windows

package nativeroot

import (
	"errors"
	"os"
	"syscall"
)

// Root confines snapshot operations to an open directory.
type Root struct {
	root *os.Root
}

func openRoot(dir string) (*Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Root{root: root}, nil
}

func (r *Root) Close() error {
	return r.root.Close()
}

func (r *Root) Stat(name string) (os.FileInfo, error) {
	if name != "." {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrInvalid}
	}
	return r.root.Stat(name)
}

func (r *Root) Lstat(name string) (os.FileInfo, error) {
	return r.root.Lstat(name)
}

func (r *Root) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	if !validOpen(flag&^syscall.O_NONBLOCK, perm) {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrInvalid}
	}
	// Keep a FIFO or symlink substitution from blocking or redirecting a read.
	f, err := r.root.OpenFile(name, flag|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, perm)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = &os.PathError{Op: "open", Path: name, Err: os.ErrInvalid}
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func (r *Root) MkdirAll(name string, perm os.FileMode) error {
	if perm != 0o700 {
		return &os.PathError{Op: "mkdir", Path: name, Err: os.ErrInvalid}
	}
	return r.root.MkdirAll(name, perm)
}

func (r *Root) regular(name string) error {
	info, err := r.root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return &os.PathError{Op: "lstat", Path: name, Err: os.ErrInvalid}
	}
	return nil
}

func (r *Root) Remove(name string) error {
	if err := r.regular(name); err != nil {
		return err
	}
	return r.root.Remove(name)
}

func (r *Root) Rename(oldname, newname string) error {
	if !sameParent(oldname, newname) {
		return &os.LinkError{Op: "rename", Old: oldname, New: newname, Err: os.ErrInvalid}
	}
	if err := r.regular(oldname); err != nil {
		return err
	}
	if err := r.regular(newname); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return r.root.Rename(oldname, newname)
}
