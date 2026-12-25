//go:build !windows

package nativeroot

import "os"

// Root confines filesystem operations to a single directory tree.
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

func (r *Root) Stat(name string) (os.FileInfo, error) {
	return r.root.Stat(name)
}

func (r *Root) Lstat(name string) (os.FileInfo, error) {
	return r.root.Lstat(name)
}

func (r *Root) OpenFile(name string, flag int, perm os.FileMode) (*os.File, error) {
	return r.root.OpenFile(name, flag, perm)
}

func (r *Root) Mkdir(name string, perm os.FileMode) error {
	return r.root.Mkdir(name, perm)
}

func (r *Root) MkdirAll(name string, perm os.FileMode) error {
	return r.root.MkdirAll(name, perm)
}

func (r *Root) Remove(name string) error {
	return r.root.Remove(name)
}

func (r *Root) RemoveAll(name string) error {
	return r.root.RemoveAll(name)
}

func (r *Root) Rename(oldname, newname string) error {
	return r.root.Rename(oldname, newname)
}

func (r *Root) Link(oldname, newname string) error {
	return r.root.Link(oldname, newname)
}
