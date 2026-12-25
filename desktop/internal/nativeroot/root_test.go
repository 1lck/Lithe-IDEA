package nativeroot

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestSnapshotRejectsDirectoryAndCrossDirectoryMutation(t *testing.T) {
	dir := t.TempDir()
	root := openTestRoot(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "remote"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "temp"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Rename("temp", filepath.Join("remote", "connections.json")); err == nil {
		t.Fatal("cross-directory rename succeeded")
	}
	if err := root.Remove("remote"); err == nil {
		t.Fatal("removed an empty directory")
	}
	if _, err := root.Stat("temp"); err == nil {
		t.Fatal("Stat accepted a non-root path")
	}
	requireOpenError(t, root, "temp", os.O_RDWR|os.O_TRUNC, os.ErrInvalid)
	if data, err := os.ReadFile(filepath.Join(dir, "temp")); err != nil || string(data) != "original" {
		t.Fatalf("source changed: %q, %v", data, err)
	}
}

func openTestRoot(t *testing.T, dir string) *Root {
	t.Helper()
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Errorf("close root: %v", err)
		}
	})
	return root
}

func requireOpenError(t *testing.T, root *Root, name string, flag int, want error) {
	t.Helper()
	f, err := root.OpenFile(name, flag, 0o600)
	if f != nil {
		t.Fatalf("OpenFile(%q, %x) returned a file: %v", name, flag, errors.Join(err, f.Close()))
	}
	if err == nil || (want != nil && !errors.Is(err, want)) {
		t.Fatalf("OpenFile(%q, %x) = %v; want failure matching %v", name, flag, err, want)
	}
}

func TestRootBasicOperations(t *testing.T) {
	dir := t.TempDir()
	checkSnapshot(t, dir, openTestRoot(t, dir))
}

func checkSnapshot(t *testing.T, dir string, root *Root) {
	t.Helper()
	if info, err := root.Stat("."); err != nil || !info.IsDir() {
		t.Fatalf("Stat(.) = %v, %v; want dir", info, err)
	}
	rel := filepath.Join("remote", "connections.json")
	if _, err := root.Lstat(rel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat missing = %v; want os.ErrNotExist", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "remote")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing read created a directory: %v", err)
	}
	if err := root.MkdirAll("remote", 0o700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join("remote", ".lithe-config-test.tmp")
	const create = os.O_CREATE | os.O_EXCL | os.O_RDWR
	for _, text := range []string{"first", "second"} {
		f, err := root.OpenFile(tmp, create, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.WriteString(text)
		if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
			t.Fatal(err)
		}
		requireOpenError(t, root, tmp, create, os.ErrExist)
		if err := root.Rename(tmp, rel); err != nil {
			t.Fatal(err)
		}
		if err := root.Remove(tmp); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cleanup after rename = %v; want missing", err)
		}
	}
	info, err := root.Lstat(rel)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("Lstat = %v, %v; want regular file", info, err)
	}
	for _, flags := range []int{os.O_RDONLY, os.O_RDWR} {
		f, err := root.OpenFile(rel, flags, 0)
		if err != nil {
			t.Fatal(err)
		}
		opened, statErr := f.Stat()
		data, readErr := io.ReadAll(f)
		if err := errors.Join(statErr, readErr, f.Close()); err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(info, opened) || string(data) != "second" {
			t.Fatalf("opened a different snapshot: %v, %q", opened, data)
		}
	}
	if err := root.Remove(rel); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, rel)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file remained after Remove: %v", err)
	}
}
