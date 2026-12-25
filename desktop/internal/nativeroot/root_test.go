package nativeroot

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRootBasicOperations(t *testing.T) {
	dir := t.TempDir()
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Errorf("close root: %v", err)
		}
	}()

	if root.Name() != dir {
		t.Fatalf("Name() = %q; want %q", root.Name(), dir)
	}
	if info, err := root.Stat("."); err != nil || !info.IsDir() {
		t.Fatalf("Stat(.) = %v, %v; want dir", info, err)
	}
	rel := filepath.Join("remote", "connections.json")
	if _, err := root.Lstat(rel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Lstat missing = %v; want os.ErrNotExist", err)
	}
	if err := root.MkdirAll("remote", 0o700); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join("remote", "connections.tmp")
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("ok")); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := root.Rename(tmp, rel); err != nil {
		t.Fatal(err)
	}
	rf, err := root.Open(rel)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(rf)
	_ = rf.Close()
	if err != nil || string(data) != "ok" {
		t.Fatalf("read = %q, %v; want ok", data, err)
	}
	if err := root.Remove(rel); err != nil {
		t.Fatal(err)
	}
	if err := root.RemoveAll("remote"); err != nil {
		t.Fatal(err)
	}
}
